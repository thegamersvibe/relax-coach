package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type packTransport struct {
	testTransport
	packErr    error
	packCalls  int
	lastFormat int
	officer    bool
	nightFails int
}

func (f *packTransport) Me(context.Context) (Identity, error) {
	return Identity{Role: "officer", IsOfficer: f.officer}, nil
}
func (f *packTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "night")
	if f.nightFails > 0 {
		f.nightFails--
		return NightResult{}, &Refusal{Status: 503, Code: "unavailable"}
	}
	return NightResult{OK: true, Action: "insert", ID: "row"}, nil
}
func (f *packTransport) UploadPack(ctx context.Context, p PackInput) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.packCalls++
	var manifest packManifest
	_ = json.Unmarshal(p.Manifest, &manifest)
	f.lastFormat = manifest.FormatVersion
	f.calls = append(f.calls, "pack")
	return f.packErr
}
func queuedPackInput(t *testing.T) RawInput {
	in := rawInput(t, []byte("synthetic log\n"))
	p := syntheticPack(t, 1)
	var n map[string]any
	_ = json.Unmarshal(in.Nights[0].Bytes, &n)
	n["nightId"] = p.NightID
	n["contentHash"] = strings.Repeat("b", 64)
	in.Nights[0].Bytes, _ = json.Marshal(n)
	in.Nights[0].Packs = []PackInput{p}
	return in
}
func TestPackQueueFailSoftAndDurableRetry(t *testing.T) {
	dir := t.TempDir()
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.PackMessage, "Browse pack") })
	m.Close()
	if got := f.seen(); got != "night,raw,pack" {
		t.Fatal("pack blocked original work", got)
	}
	data, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state uploadState
	if json.Unmarshal(data, &state) != nil || len(state.Jobs) != 1 || !state.Jobs[0].RawDone || state.Jobs[0].RetryAfter.IsZero() {
		t.Fatal("pack retry not durable")
	}
	next, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	next.Start()
	time.Sleep(25 * time.Millisecond)
	if got := f.seen(); got != "night,raw,pack" {
		t.Fatal("restart bypassed pack deadline", got)
	}
	next.mu.Lock()
	due := next.state.Jobs[0].RetryAfter
	next.now = func() time.Time { return due }
	next.mu.Unlock()
	f.mu.Lock()
	f.packErr = nil
	f.mu.Unlock()
	next.Wake()
	waitStatus(t, next, func(s Status) bool { return s.Pending == 0 && !s.Busy })
	if got := f.seen(); got != "night,raw,pack,pack" {
		t.Fatal("resume repeated accepted night/raw", got)
	}
}
func TestPackQueuePermanentRefusalDoesNotRetireRaw(t *testing.T) {
	for _, tc := range []struct {
		name    string
		officer bool
		failure error
	}{{"revision", true, &Refusal{Status: 409, Code: "revision_mismatch"}}, {"member", false, nil}, {"local", true, errors.New("local pack failure")}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &packTransport{testTransport: testTransport{linked: true}, officer: tc.officer, packErr: tc.failure}
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.Enqueue(queuedPackInput(t)); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
			if !strings.Contains(f.seen(), "night,raw") || strings.Contains(f.seen(), "abandon") {
				t.Fatal(f.seen())
			}
			if !tc.officer && strings.Contains(f.seen(), "pack") {
				t.Fatal("member pack sent")
			}
		})
	}
}
