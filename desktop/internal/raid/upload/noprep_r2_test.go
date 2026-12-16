package upload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startWithPrepAndPark runs a real start with the excerpt against an empty
// site and parks the job in whole-file verification; it returns the closed
// manager's client, fake, the job's saved choice and its frozen copy path.
func startWithPrepAndPark(t *testing.T) (*Client, *rawContractFake, queued, string) {
	t.Helper()
	c, f := newRawContract(t)
	c.backoff = time.Microsecond
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	in.PrepExcerpt = []byte(prepFixture)
	f.wholeFileYields = MaxParts + 5
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(Status) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.state.Jobs) == 1 && m.state.Jobs[0].Verifying
	})
	m.Close()
	state, _ := readUploadState(t, c.dir)
	j := state.Jobs[0]
	if j.StartPrep == nil || j.StartPrep.Prep == nil || *j.StartPrep.Prep != *j.Input.Prep {
		t.Fatalf("start with the excerpt saved %+v", j.StartPrep)
	}
	f.mu.Lock()
	f.wholeFileYields = 0
	f.mu.Unlock()
	return c, f, j, filepath.Join(c.dir, prepDir, j.Input.Prep.SHA256+".gz")
}

func reopen(t *testing.T, c *Client, f *rawContractFake) (*Client, *Manager) {
	t.Helper()
	c2, err := NewClient(f.url, c.dir)
	if err != nil {
		t.Fatal(err)
	}
	c2.backoff = time.Microsecond
	m, err := NewManager(c.dir, c2)
	if err != nil {
		t.Fatal(err)
	}
	return c2, m
}

// R2 F1: a job retired after its start saved a prep choice (the retire
// queues the abandon, so the site row goes) is resumed after the start sweep
// took its >7-day-old frozen copy. The next start must be derived afresh:
// admitted prep-less and completed, never ErrPrepVanished on a choice whose
// row was abandoned.
func TestRetiredJobWithSweptPrepResumesPrepLess(t *testing.T) {
	c, f, _, copyPath := startWithPrepAndPark(t)
	_, m := reopen(t, c, f)
	stopJob(t, m, 0) // the real retireJob: stopped, abandon queued
	m.mu.Lock()
	retired := m.state.Jobs[0]
	m.mu.Unlock()
	m.Close()
	if !retired.Stopped {
		t.Fatal("job not retired")
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(copyPath, old, old); err != nil {
		t.Fatal(err)
	}
	var sent []Manifest
	f.mu.Lock()
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	f.mu.Unlock()
	c2, m2 := reopen(t, c, f) // start sweep
	defer m2.Close()
	if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
		t.Fatalf("start sweep kept the stopped job's old copy: %v", err)
	}
	m2.Start()
	if err := m2.Retry(); err != nil { // owner Retry resumes the job
		t.Fatal(err)
	}
	s := waitStatus(t, m2, func(s Status) bool { return !s.Busy && (s.Pending == 0 || strings.Contains(s.Message, "stopped")) })
	if strings.Contains(s.Message, ErrPrepVanished.Error()) || !strings.Contains(s.Message, "uploaded and confirmed") {
		t.Fatalf("resumed job: %q", s.Message)
	}
	state, _ := readUploadState(t, c.dir)
	if len(state.Jobs) != 0 || len(state.Abandon) != 0 {
		t.Fatalf("left in state: jobs %+v abandon %v", state.Jobs, state.Abandon)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.abandons != 1 || !f.complete || f.manifest.Prep != nil {
		t.Fatalf("site abandons=%d complete=%t prep=%+v", f.abandons, f.complete, f.manifest.Prep)
	}
	if len(sent) != 1 || sent[0].Prep != nil {
		t.Fatalf("want one fresh prep-less start, got preps %v", sentPreps(sent))
	}
	if prep, ok := c2.completeReceipt(f.manifest.RawHash); !ok || prep != nil {
		t.Fatalf("receipt complete=%t prep %+v", ok, prep)
	}
}

// R2 M3: a live (not stopped) job whose saved choice is the excerpt, whose
// frozen copy is gone, on a pass that may send objects (not verifying), must
// stop with ErrPrepVanished before any start: neither a prep-less start (the
// site row has prep: a conflict) nor a start that declares bytes it cannot
// send.
func TestSavedPrepVanishedStopsBeforeAnyStart(t *testing.T) {
	c, f, _, copyPath := startWithPrepAndPark(t)
	// The site still holds the prep row but needs the objects again (the
	// job's next pass is a transfer, not verification).
	f.mu.Lock()
	f.verifying, f.finishVerified, f.confirmed, f.puts = false, 0, nil, nil
	for k := range f.objects {
		delete(f.objects, k)
	}
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	f.quietConflict = true
	f.mu.Unlock()
	_, m := reopen(t, c, f)
	defer m.Close()
	m.mu.Lock()
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	s.Jobs[0].Verifying, s.Jobs[0].VerifyPolls, s.Jobs[0].RetryAfter = false, 0, time.Time{}
	err := m.saveLocked(s)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(copyPath); err != nil {
		t.Fatal(err)
	}
	m.Start()
	st := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.Message, "stopped") })
	if !strings.Contains(st.Message, ErrPrepVanished.Error()) {
		t.Fatalf("status %q, want ErrPrepVanished", st.Message)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(sent) != 0 || len(f.puts) != 0 {
		t.Fatalf("sent starts with preps %v and puts %v after the copy vanished", sentPreps(sent), f.puts)
	}
}
