package upload

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedSiteRow gives the fake site a row for in's manifest built with prep
// (or without), as an earlier start left it: pending with no object, or
// verifying with every object confirmed and whole-file verification due.
func seedSiteRow(t *testing.T, c *Client, f *rawContractFake, in RawInput, prep *PrepDescriptor, verifying bool) Manifest {
	t.Helper()
	in.Prep = prep
	p, err := Prepare(context.Background(), filepath.Join(c.dir, "staging"), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if (prep == nil) != (p.Manifest.Prep == nil) {
		t.Fatalf("seed manifest prep %+v, want %+v", p.Manifest.Prep, prep)
	}
	f.manifest = p.Manifest
	n := len(f.objectDigests())
	f.generation, f.keys = make([]int, n), make([]string, n)
	for i := range f.keys {
		f.keys[i] = f.key(i)
	}
	f.starts = 1 // the earlier start that made the row
	if verifying {
		for i := 0; i < n; i++ {
			data, err := os.ReadFile(p.objectPath(i))
			if err != nil {
				t.Fatal(err)
			}
			f.objects[f.keys[i]] = data
			f.confirmed = append(f.confirmed, i)
		}
		f.finishVerified = p.Manifest.PartCount
		f.verifying = true
	}
	return p.Manifest
}

func readUploadState(t *testing.T, dir string) (uploadState, []byte) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	var s uploadState
	if err != nil || json.Unmarshal(data, &s) != nil {
		t.Fatalf("upload state: %v %s", err, data)
	}
	return s, data
}

// checkCompleted: the job finished as one complete raw upload whose receipt
// records prep exactly as the site row holds it, with nothing abandoned.
func checkCompleted(t *testing.T, m *Manager, c *Client, f *rawContractFake, hash string, wantPrep *PrepDescriptor) {
	t.Helper()
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if !strings.Contains(s.Message, "uploaded and confirmed") {
		t.Fatalf("status %q, want the confirmed upload", s.Message)
	}
	state, _ := readUploadState(t, c.dir)
	if len(state.Abandon) != 0 {
		t.Fatalf("raw queued for abandon: %v", state.Abandon)
	}
	for _, j := range state.Jobs {
		if j.Stopped || !j.RawDone {
			t.Fatalf("job left stopped or unfinished: %+v", j)
		}
	}
	f.mu.Lock()
	complete, abandons := f.complete, f.abandons
	f.mu.Unlock()
	if !complete || abandons != 0 {
		t.Fatalf("site complete=%t abandons=%d", complete, abandons)
	}
	prep, ok := c.completeReceipt(hash)
	if !ok || (prep == nil) != (wantPrep == nil) || prep != nil && *prep != *wantPrep {
		t.Fatalf("receipt complete=%t prep %+v, want %+v", ok, prep, wantPrep)
	}
}

// The no-prep fallback, end to end through the worker: the site holds a
// prep-less row (a <=1.9.9 start from another PC), so the start with the
// excerpt is refused upload_conflict and the prep-less retry is admitted.
// Whole-file verification is then still pending; the verifying pass must use
// the choice that start made (no prep), accept the site's "complete" and
// write a prep-less receipt. Before the fix it rebuilt the manifest with prep,
// expected one object more, rejected "complete" as unexpected_response and
// abandoned the raw.
func TestNoPrepFallbackVerifiesAndCompletes(t *testing.T) {
	c, f := newRawContract(t)
	c.backoff = time.Microsecond
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	seedSiteRow(t, c, f, in, nil, false)
	f.quietConflict = true
	f.wholeFileYields = 1
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in.PrepExcerpt = []byte(prepFixture)
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	frozen := m.state.Jobs[0].Input.Prep
	m.mu.Unlock()
	if frozen == nil {
		t.Fatal("the excerpt was not frozen with the job")
	}
	m.Start()
	checkCompleted(t, m, c, f, f.manifest.RawHash, nil)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(sent) != 2 || sent[0].Prep == nil || *sent[0].Prep != *frozen || sent[1].Prep != nil {
		t.Fatalf("want the excerpt start, then one prep-less start and no start while verifying: preps %v", sentPreps(sent))
	}
	if f.finishes != 2 {
		t.Fatalf("finishes %d, want the pending one and the verifying pass's", f.finishes)
	}
}

// An older stored job (no saved choice) that is waiting for verification
// resumes and completes whichever row the site holds. The choice is derived
// once, as the start makes it (one start: the excerpt, falling back
// prep-less on upload_conflict), saved, and never abandons the raw.
func TestOldVerifyingJobWithoutSavedChoiceCompletes(t *testing.T) {
	for _, rowPrep := range []bool{false, true} {
		name := "prep-less-row"
		if rowPrep {
			name = "prep-row"
		}
		t.Run(name, func(t *testing.T) {
			c, f := newRawContract(t)
			c.backoff = time.Microsecond
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			in := rawInput(t, []byte("synthetic whole log\r\n"))
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			in.PrepExcerpt = []byte(prepFixture)
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			// The job as an older build saved it while whole-file
			// verification was pending: started, verifying, no choice.
			m.mu.Lock()
			s := m.state
			s.Jobs = append([]queued(nil), s.Jobs...)
			frozenIn := s.Jobs[0].Input
			s.Jobs[0].Started, s.Jobs[0].RawInput = true, &frozenIn
			s.Jobs[0].Verifying, s.Jobs[0].VerifyPolls = true, 1
			err = m.saveLocked(s)
			m.mu.Unlock()
			m.Close()
			if err != nil {
				t.Fatal(err)
			}
			_, data := readUploadState(t, c.dir)
			if strings.Contains(string(data), "startPrep") {
				t.Fatalf("old job fixture carries a saved choice: %s", data)
			}
			var rowDesc *PrepDescriptor
			if rowPrep {
				rowDesc = frozenIn.Prep
			}
			seedSiteRow(t, c, f, in, rowDesc, true)
			f.quietConflict = true
			m2, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			defer m2.Close()
			m2.Start()
			checkCompleted(t, m2, c, f, f.manifest.RawHash, rowDesc)
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.puts) != 0 {
				t.Fatalf("verified objects re-sent: %v", f.puts)
			}
		})
	}
}
