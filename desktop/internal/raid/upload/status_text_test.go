package upload

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Status text after the /me refresh that Wake and Retry ask for, and while an
// upload-only job is held: the line must say what is happening to the queue.

// unknownSite is a /me answer that is neither true nor false: the site could
// not read its switch.
var unknownSite = Identity{Role: "officer", IsOfficer: true}

// A build with the switch off never asks the site's switch (server_scoring_off.go):
// Retry and Wake with nothing queued keep 1.9.7's behavior, no extra /me and
// the status line as the last pass left it.
func TestSwitchOffBuildRefreshAsksNoMe(t *testing.T) {
	f := &testTransport{linked: true}
	m, err := newManager(t.TempDir(), f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	if err := m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
		t.Fatal(err)
	}
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 && strings.Contains(s.Message, "uploaded") })
	before, calls := s.Message, strings.Count(f.seen(), "me")
	m.mu.Lock()
	later := time.Now().Add(MeRefreshInterval + time.Second)
	m.now = func() time.Time { return later }
	m.mu.Unlock()
	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	workerDrained(t, m)
	s = m.Status()
	if got := strings.Count(f.seen(), "me"); got != calls {
		t.Fatalf("switch-off build: Retry/Wake with nothing queued asked /me: %d -> %d", calls, got)
	}
	if s.Message != before {
		t.Fatalf("switch-off build: Retry/Wake rewrote the status: %q -> %q", before, s.Message)
	}
}

// A queued job waits (the log is still being written). Retry asks /me in a
// build with the switch on (so Upload log can appear) but must not replace the
// job's waiting line with "Linked..." while it is still pending. Both builds.
func TestRetryRefreshKeepsPendingJobMessage(t *testing.T) {
	for _, build := range []bool{false, true} {
		t.Run(map[bool]string{false: "switch off", true: "switch on"}[build], func(t *testing.T) { retryKeepsWaitingLine(t, build) })
	}
}

func retryKeepsWaitingLine(t *testing.T, build bool) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, build)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := rawInput(t, []byte("synthetic\n"))
	now := time.Now()
	if err := os.Chtimes(in.Path, now, now); err != nil {
		t.Fatal(err)
	}
	m.Start()
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
	calls := strings.Count(f.seen(), "me")
	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	if build {
		waitStatus(t, m, func(Status) bool { return strings.Count(f.seen(), "me") > calls })
	}
	time.Sleep(60 * time.Millisecond)
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy })
	if s.Pending != 1 || s.Message != errSourceBusy.Error() {
		t.Fatalf("build switch %t: Retry refresh replaced the waiting job's line: pending=%d message=%q", build, s.Pending, s.Message)
	}
}

// An upload-only job held while the site's switch is unknown: every pass that
// holds it says so, not only the one that picked it while the switch was on.
// After a restart (the switch is never saved) and after the held backoff the
// line is UploadOnlySiteHeld with Pending=1, never "Linked...".
func TestUploadOnlyHeldStatusEveryPass(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	m.Close()

	f.answer(unknownSite)
	f.reset()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.retryBase = 20 * time.Millisecond
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") })
	if s.Pending != 1 || s.Message != UploadOnlySiteHeld {
		t.Fatalf("after restart, held job: pending=%d message=%q", s.Pending, s.Message)
	}
	// The held backoff's timed pass asks /me again and still holds the job.
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(f.seen(), "me") >= 2 })
	s = waitStatus(t, m, func(s Status) bool { return !s.Busy })
	if s.Pending != 1 || s.Message != UploadOnlySiteHeld || strings.Contains(f.seen(), "raw") {
		t.Fatalf("after the held backoff: pending=%d message=%q calls=%s", s.Pending, s.Message, f.seen())
	}
}

// Same session: the job was queued while on, the next /me answers unknown
// before the worker picks it. The pass holds it and says so.
func TestUploadOnlyHeldStatusSameSession(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	f.answer(unknownSite)
	f.reset()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") })
	if s.Pending != 1 || s.Message != UploadOnlySiteHeld {
		t.Fatalf("held job: pending=%d message=%q", s.Pending, s.Message)
	}
}

// workerDrained returns once every pass started before it has finished. The
// worker takes one kick per pass from a buffer of one: the second of two
// blocking sends goes through only after the worker took the first, so it is
// back at the top of its loop and every earlier pass is done.
func workerDrained(t *testing.T, m *Manager) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for range 2 {
		select {
		case m.kick <- struct{}{}:
		case <-deadline:
			t.Fatalf("worker did not take its kicks: %+v", m.Status())
		}
	}
}
