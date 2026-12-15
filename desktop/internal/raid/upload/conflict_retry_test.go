package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// redeclares is site 0048's admission check: the two manifests are equal
// except for nightIds.
func redeclares(a, b Manifest) bool {
	a.NightIDs, b.NightIDs = nil, nil
	return reflect.DeepEqual(a, b)
}

func receiptPath(c *Client, hash string) string {
	return filepath.Join(c.dir, "raw-"+hash+".json")
}

func resplit(t *testing.T, in *RawInput, id string) {
	t.Helper()
	var night map[string]any
	if err := json.Unmarshal(in.Nights[0].Bytes, &night); err != nil {
		t.Fatal(err)
	}
	night["nightId"] = id
	in.Nights[0].Bytes, _ = json.Marshal(night)
	in.Nights[0].Name = "raid-20260101-" + id[:8] + ".json"
}

func sentPreps(sent []Manifest) []*PrepDescriptor {
	out := []*PrepDescriptor{}
	for _, m := range sent {
		out = append(out, m.Prep)
	}
	return out
}

// R3-1 / F3: a raw stored complete WITHOUT prep (a <=1.9.9 upload from
// another PC, or this PC with its receipt lost) is first sent by this build
// with its excerpt. The site compares manifests exactly (0042:655) and
// answers upload_conflict; the app retries once with a fresh prep-less
// manifest, which matches the stored row (or, re-split, is a 0048 re-declare).
func TestConflictRetriesOncePrepLessWithoutReceipt(t *testing.T) {
	for _, split := range []bool{false, true} {
		name := "same-ids"
		if split {
			name = "resplit"
		}
		t.Run(name, func(t *testing.T) {
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			in := rawInput(t, []byte("synthetic whole log\r\n"))
			if err := c.UploadRaw(context.Background(), in); err != nil || !f.complete || f.manifest.Prep != nil {
				t.Fatalf("first upload %v %+v", err, f.manifest)
			}
			hash := f.manifest.RawHash
			if err := os.Remove(receiptPath(c, hash)); err != nil { // another PC / lost receipt
				t.Fatal(err)
			}
			newID := strings.Repeat("c", 64)
			if split {
				resplit(t, &in, newID)
				f.redeclare = true
			}
			d, err := FreezePrep(c.dir, []byte(prepFixture))
			if err != nil {
				t.Fatal(err)
			}
			in.Prep = d
			var sent []Manifest
			f.onStart = func(m Manifest) { sent = append(sent, m) }
			f.quietConflict = true
			puts := len(f.puts)
			if err = c.UploadRaw(context.Background(), in); err != nil {
				t.Fatalf("re-upload without the receipt: %v (sent preps %v)", err, sentPreps(sent))
			}
			if len(sent) != 2 || sent[0].Prep == nil || *sent[0].Prep != *d || sent[1].Prep != nil || len(f.puts) != puts {
				t.Fatalf("want one start with the excerpt, then one prep-less retry and no transfer: preps %v puts %v", sentPreps(sent), f.puts)
			}
			if split && (!containsString(sent[1].NightIDs, newID) || f.redeclares != 1) {
				t.Fatalf("retry must carry the fresh night ids: %+v redeclares %d", sent[1].NightIDs, f.redeclares)
			}
			if _, ok := c.completeReceipt(hash); !ok {
				t.Fatal("the retried upload left no complete receipt")
			}
		})
	}
}

// The prep-less retry is made once: when it conflicts too, the conflict is
// the answer, and an upload that carried no excerpt is never retried.
func TestConflictRetryIsOnceAndOnlyForAnExcerpt(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	if err := c.UploadRaw(context.Background(), in); err != nil || !f.complete {
		t.Fatal(err)
	}
	_ = os.Remove(receiptPath(c, f.manifest.RawHash))
	resplit(t, &in, strings.Repeat("c", 64)) // no 0048 in this fake: any change conflicts
	d, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = d
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	f.quietConflict = true
	err := c.UploadRaw(context.Background(), in)
	var r *Refusal
	if !errors.As(err, &r) || r.Code != "upload_conflict" || len(sent) != 2 || sent[0].Prep == nil || sent[1].Prep != nil {
		t.Fatalf("err %v, sent preps %v: want upload_conflict after exactly one prep-less retry", err, sentPreps(sent))
	}
	sent = nil
	in.Prep = nil
	err = c.UploadRaw(context.Background(), in)
	if !errors.As(err, &r) || r.Code != "upload_conflict" || len(sent) != 1 {
		t.Fatalf("a prep-less upload is not retried: err %v starts %d", err, len(sent))
	}
}

// F2 / R3-2: the complete receipt keeps the prep descriptor the site
// stored. A re-send after a re-capture replays that descriptor (never the
// new capture, never prep-less), so the manifest equals the stored row even
// though the frozen copy is long gone, and a re-split night differs only in
// nightIds (0048 re-declare).
func TestReceiptKeepsSentPrepAndResendReplaysIt(t *testing.T) {
	for _, split := range []bool{false, true} {
		name := "same-ids"
		if split {
			name = "resplit"
		}
		t.Run(name, func(t *testing.T) {
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			in := rawInput(t, []byte("synthetic whole log\r\n"))
			first, err := FreezePrep(c.dir, []byte(prepFixture))
			if err != nil {
				t.Fatal(err)
			}
			in.Prep = first
			if err = c.UploadRaw(context.Background(), in); err != nil || !f.complete || f.manifest.Prep == nil {
				t.Fatalf("first upload %v %+v", err, f.manifest)
			}
			hash := f.manifest.RawHash
			data, err := os.ReadFile(receiptPath(c, hash))
			if err != nil {
				t.Fatal(err)
			}
			var receipt struct {
				Prep *PrepDescriptor `json:"prep"`
			}
			if json.Unmarshal(data, &receipt) != nil || receipt.Prep == nil || *receipt.Prep != *first {
				t.Fatalf("complete receipt %s does not keep the sent prep %+v", data, first)
			}
			var old rawSummary // a <=1.9.10 reader of the same file
			if json.Unmarshal(data, &old) != nil || old.RawHash != hash || old.Status != "complete" {
				t.Fatalf("older reader: %s", data)
			}
			// The job ended: its frozen copy is gone. A re-capture freezes new bytes.
			_ = os.Remove(filepath.Join(c.dir, prepDir, first.SHA256+".gz"))
			second, _ := FreezePrep(c.dir, []byte(strings.Replace(prepFixture, "nights={}", "nights={} ", 1)))
			in.Prep = second
			newID := strings.Repeat("c", 64)
			if split {
				resplit(t, &in, newID)
				f.redeclare = true
			}
			var sent []Manifest
			f.onStart = func(m Manifest) { sent = append(sent, m) }
			f.quietConflict = true
			puts := len(f.puts)
			if err = c.UploadRaw(context.Background(), in); err != nil {
				t.Fatalf("re-send: %v (sent preps %v)", err, sentPreps(sent))
			}
			if len(sent) != 1 || sent[0].Prep == nil || *sent[0].Prep != *first || len(f.puts) != puts {
				t.Fatalf("want one start replaying the stored prep %+v, no transfer: preps %v puts %v", first, sentPreps(sent), f.puts)
			}
			if split && (!containsString(sent[0].NightIDs, newID) || f.redeclares != 1) {
				t.Fatalf("re-split replay %+v redeclares %d", sent[0].NightIDs, f.redeclares)
			}
			data, _ = os.ReadFile(receiptPath(c, hash))
			receipt.Prep = nil
			if json.Unmarshal(data, &receipt) != nil || receipt.Prep == nil || *receipt.Prep != *first {
				t.Fatalf("the replayed receipt lost its prep: %s", data)
			}
		})
	}
}

// Replaces TestReuploadAfterRecaptureSendsNoExcerpt (which pinned the r3
// prep-less re-send that the site refuses): the re-capture is never sent;
// the first excerpt's descriptor is.
func TestReuploadAfterRecaptureReplaysTheFirstExcerpt(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	first, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = first
	if err := c.UploadRaw(context.Background(), in); err != nil || !f.complete || f.manifest.Prep == nil {
		t.Fatalf("first upload %v %+v", err, f.manifest)
	}
	second, _ := FreezePrep(c.dir, []byte(strings.Replace(prepFixture, "nights={}", "nights={} ", 1)))
	in.Prep = second
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	f.quietConflict = true // the site compares manifests exactly (0042:655)
	if err := c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].Prep == nil || *sent[0].Prep != *first || len(f.puts) != 2 {
		t.Fatalf("re-capture re-upload sent preps %v puts %v", sentPreps(sent), f.puts)
	}
}

func stopJob(t *testing.T, m *Manager, i int) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state
	retireJob(&s, s.Jobs[i])
	s.Jobs[i].Failures = 3
	s.Jobs[i].RetryAfter = time.Now().Add(24 * time.Hour) // the loop must not revive it here
	if err := m.saveLocked(s); err != nil {
		t.Fatal(err)
	}
}

// F1: a stopped job is still in state, and resume/Retry revive it, so its
// frozen copy is live: it survives every save, and the revived job's
// excerpt is intact (no prep-less re-send that the site would refuse).
func TestStoppedJobKeepsItsFrozenPrep(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, &testTransport{linked: true, hold: make(chan struct{})})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	a := rawInput(t, []byte("synthetic a\n"))
	a.PrepExcerpt = []byte(prepFixture)
	if err = m.Enqueue(a); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	d := *m.state.Jobs[0].Input.Prep
	m.mu.Unlock()
	stopJob(t, m, 0)
	if got := prepFiles(t, dir); len(got) != 1 || got[0] != d.SHA256+".gz" {
		t.Fatalf("stopped job's copy after save: %v", got)
	}
	m.mu.Lock()
	s := m.state
	resumeJobs(&s, time.Time{}) // owner Retry
	err = m.saveLocked(s)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = frozenPrep(dir, d); err != nil {
		t.Fatalf("revived job lost its excerpt: %v", err)
	}
}

// F1: the start sweep takes a stopped job's copy only once it is 7 days
// old; a fresh one survives a restart.
func TestStartupSweepTakesOnlyOldStoppedCopies(t *testing.T) {
	for _, age := range []time.Duration{time.Hour, 8 * 24 * time.Hour} {
		dir := t.TempDir()
		m, err := NewManager(dir, &testTransport{linked: true, hold: make(chan struct{})})
		if err != nil {
			t.Fatal(err)
		}
		a := rawInput(t, []byte("synthetic a\n"))
		a.PrepExcerpt = []byte(prepFixture)
		if err = m.Enqueue(a); err != nil {
			t.Fatal(err)
		}
		m.mu.Lock()
		name := m.state.Jobs[0].Input.Prep.SHA256 + ".gz"
		m.mu.Unlock()
		stopJob(t, m, 0)
		m.Close()
		when := time.Now().Add(-age)
		_ = os.Chtimes(filepath.Join(dir, prepDir, name), when, when)
		m2, err := NewManager(dir, &testTransport{linked: true, hold: make(chan struct{})})
		if err != nil {
			t.Fatal(err)
		}
		got := prepFiles(t, dir)
		m2.Close()
		kept := len(got) == 1 && got[0] == name
		if want := age < prepStaleAge; kept != want {
			t.Fatalf("stopped copy aged %v after restart: %v (want kept=%v)", age, got, want)
		}
	}
}

// cleanPrepLocked deletes only <64 lowercase hex>.gz regular files in a real
// prep directory: never other names, and never through a symlinked prep dir.
func TestCleanPrepOnlyHexNamesAndNoSymlinkFollow(t *testing.T) {
	t.Run("names", func(t *testing.T) {
		dir := t.TempDir()
		m, err := NewManager(dir, &testTransport{linked: true})
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		p := filepath.Join(dir, prepDir)
		_ = os.MkdirAll(p, 0700)
		keep := []string{"notes.gz", strings.Repeat("A", 64) + ".gz", strings.Repeat("a", 63) + ".gz", strings.Repeat("a", 64) + ".gz.bak", strings.Repeat("g", 64) + ".gz"}
		gone := strings.Repeat("a", 64) + ".gz"
		for _, n := range append(keep, gone) {
			if err = os.WriteFile(filepath.Join(p, n), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		m.mu.Lock()
		m.cleanPrepLocked(0)
		m.mu.Unlock()
		got := strings.Join(prepFiles(t, dir), ",")
		for _, n := range keep {
			if !strings.Contains(got, n) {
				t.Fatalf("deleted a non-prep name %s: left %s", n, got)
			}
		}
		if strings.Contains(got, gone+",") || strings.HasSuffix(got, gone) {
			t.Fatalf("unreferenced prep copy kept: %s", got)
		}
	})
	t.Run("symlinked-dir", func(t *testing.T) {
		dir := t.TempDir()
		m, err := NewManager(dir, &testTransport{linked: true})
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		outside := t.TempDir()
		victim := filepath.Join(outside, strings.Repeat("b", 64)+".gz")
		if err = os.WriteFile(victim, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		_ = os.RemoveAll(filepath.Join(dir, prepDir))
		if err = os.Symlink(outside, filepath.Join(dir, prepDir)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		m.mu.Lock()
		m.cleanPrepLocked(0)
		m.mu.Unlock()
		if _, err = os.Lstat(victim); err != nil {
			t.Fatalf("cleanup followed the symlinked prep dir: %v", err)
		}
	})
}

// Guard (passes on the base too): a raw first stored WITH an excerpt by
// 1.9.10, whose receipt therefore records no prep, is re-sent prep-less;
// the site (0042/0048) compares prep and answers upload_conflict, and the
// app does not retry an upload that declared no prep. Only a site change
// (ignore prep in the re-declare compare) re-admits these nights.
func TestPre1911ReceiptOfAnExcerptNightStillConflicts(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	first, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = first
	if err := c.UploadRaw(context.Background(), in); err != nil || !f.complete {
		t.Fatal(err)
	}
	hash := f.manifest.RawHash
	old, _ := json.Marshal(rawSummary{RawHash: hash, Status: "complete", Confirmed: []int{0, 1}}) // the 1.9.10 receipt shape
	if err := os.WriteFile(receiptPath(c, hash), old, 0600); err != nil {
		t.Fatal(err)
	}
	f.redeclare = true
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	f.quietConflict = true
	err := c.UploadRaw(context.Background(), in)
	var r *Refusal
	if !errors.As(err, &r) || r.Code != "upload_conflict" || len(sent) != 1 || sent[0].Prep != nil {
		t.Fatalf("err %v, sent preps %v", err, sentPreps(sent))
	}
}
