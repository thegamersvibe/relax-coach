package upload

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackQueueCollectsSupersededSnapshots(t *testing.T) {
	dir := t.TempDir()
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	first := queuedPackInput(t)
	if err = m.Enqueue(first); err != nil {
		t.Fatal(err)
	}
	next := queuedPackInput(t)
	next.Path = first.Path
	var n map[string]any
	_ = json.Unmarshal(next.Nights[0].Bytes, &n)
	n["sourceLog"].(map[string]any)["sha256"] = strings.Repeat("d", 64)
	next.Nights[0].Bytes, _ = json.Marshal(n)
	next.Nights[0].Packs = []PackInput{syntheticPack(t, 2)}
	if err = m.Enqueue(next); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "pack-*.json"))
	if len(files) != 1 || m.Status().Pending != 1 {
		t.Fatal("unreferenced superseded pack retained", len(files), m.Status())
	}
}

func TestPackQueueRetryYieldsToIndependentRaw(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool {
		return !s.Busy && s.Pending == 1 && strings.Contains(s.PackMessage, "not uploaded")
	})
	if err = m.Enqueue(rawInput(t, []byte("another synthetic source\n"))); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 1 && f.seen() == "night,raw,pack,night,raw" })
}

func TestPackQueueLocalRefusalsAreFailSoft(t *testing.T) {
	for _, kind := range []string{"size", "revision", "staging"} {
		t.Run(kind, func(t *testing.T) {
			in := queuedPackInput(t)
			dir := t.TempDir()
			switch kind {
			case "size":
				in.Nights[0].Packs = []PackInput{sizedPack(t, 1, []int{(1 << 20) + 1}, nil)}
			case "revision":
				var header map[string]any
				_ = json.Unmarshal(in.Nights[0].Bytes, &header)
				header["contentHash"] = strings.Repeat("c", 64)
				in.Nights[0].Bytes, _ = json.Marshal(header)
			case "staging":
				data, _ := json.Marshal(in.Nights[0].Packs[0])
				if err := os.Mkdir(filepath.Join(dir, "pack-"+nightContentHash(data)+".json"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			f := &packTransport{testTransport: testTransport{linked: true}, officer: true}
			m, err := NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.Enqueue(in); err != nil {
				t.Fatal("pack refused the whole queue", err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if f.seen() != "night,raw" || !strings.Contains(m.Status().PackMessage, "Browse pack not uploaded") {
				t.Fatal(f.seen(), m.Status())
			}
		})
	}
}

func TestPackQueueDoesNotStageWhenUnlinkedOrDisabled(t *testing.T) {
	for _, linked := range []bool{false, true} {
		t.Run(map[bool]string{false: "unlinked", true: "disabled"}[linked], func(t *testing.T) {
			f := &packTransport{testTransport: testTransport{linked: linked}, officer: true}
			dir := t.TempDir()
			m, err := NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if linked {
				if err = m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			if err = m.Enqueue(queuedPackInput(t)); err == nil {
				t.Fatal("admitted disabled upload")
			}
			files, err := filepath.Glob(filepath.Join(dir, "pack-*.json"))
			if err != nil || len(files) != 0 {
				t.Fatal("pack staged before admission", files, err)
			}
			m.Start()
			time.Sleep(25 * time.Millisecond)
			if f.seen() != "" {
				t.Fatal("disabled network work", f.seen())
			}
		})
	}
}

func TestPackQueueWaitsForAcceptedNightAndYields(t *testing.T) {
	in := queuedPackInput(t)
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, nightFails: 1}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 1 && f.seen() == "night,raw" })
	if !strings.Contains(m.Status().PackMessage, "night file") {
		t.Fatal("raid page has no pack dependency notice", m.Status())
	}
	if f.seen() != "night,raw" {
		t.Fatal("pack before accepted night", f.seen())
	}
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if f.seen() != "night,raw,night,pack" {
		t.Fatal("night dependency retry repeated raw", f.seen())
	}
}

func TestPackQueueUnknownStoreProbesFormatTwo(t *testing.T) {
	in := queuedPackInput(t)
	in.Nights[0].Packs = []PackInput{syntheticPack(t, 2), syntheticPack(t, 1)}
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.PackMessage, "not uploaded") })
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.state.Jobs) != 1 || m.state.Jobs[0].PackFormats[nightKey(in.Nights[0])] != 2 {
		t.Fatal("unknown store did not pin format 2")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lastFormat != 2 {
		t.Fatal("unknown store did not receive a format-2 manifest")
	}
}
