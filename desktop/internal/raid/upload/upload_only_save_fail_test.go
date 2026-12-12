package upload

import (
	"os"
	"strings"
	"testing"
	"time"
)

// readOnlyQueue makes every later queue save fail (the app folder turned
// read-only) and restores it for cleanup.
func readOnlyQueue(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	if f, err := os.CreateTemp(dir, "probe-*"); err == nil {
		f.Close()
		_ = os.Remove(f.Name())
		t.Skip("the folder is still writable (running as root?)")
	}
}

// meCallsFor runs the worker for d and counts its /me calls.
func meCallsFor(m *Manager, seen func() string, d time.Duration) int {
	m.Start()
	time.Sleep(d)
	return strings.Count(seen(), "me")
}

// The send-time officer refusal cannot save (folder read-only): the job stays
// queued, the save error is shown, and the worker backs off as other failures
// do; it does not ask /me again in a loop.
func TestUploadOnlyRefusalSaveFailBacksOff(t *testing.T) {
	f := &roleTransport{testTransport: &testTransport{linked: true}}
	f.setRole("officer")
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	siteAnswered(t, m)
	_, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	f.setRole("member")
	f.calls = nil
	readOnlyQueue(t, dir)
	if n := meCallsFor(m, f.seen, 500*time.Millisecond); n > 3 {
		t.Fatalf("/me asked %d times in 500ms with a failing save: hot loop", n)
	}
	s := m.Status()
	if strings.Contains(f.seen(), "raw") || s.Pending != 1 || !strings.Contains(s.Message, "Could not save") {
		t.Fatalf("calls %s status %+v", f.seen(), s)
	}
}

// The same for the removal when the site answers off: a failing save backs off.
func TestUploadOnlySiteOffSaveFailBacksOff(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	defer m.Close()
	f.set(false, nil)
	f.calls = nil
	readOnlyQueue(t, dir)
	if n := meCallsFor(m, f.seen, 500*time.Millisecond); n > 3 {
		t.Fatalf("/me asked %d times in 500ms with a failing save: hot loop", n)
	}
	s := m.Status()
	if strings.Contains(f.seen(), "raw") || s.Pending != 1 || !strings.Contains(s.Message, "Could not save") {
		t.Fatalf("calls %s status %+v", f.seen(), s)
	}
}
