package upload

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Astra's lead on fb34e60: a failed /me, then Officer's /me answers (site on),
// an upload-only job is queued (its waiting line), the link changes before
// the job goes out, and the new link's /me answers off, which removes the
// job. With nothing queued the line must not be a waiting line.
func TestStatusR7RelinkOffRemovalLeavesNoWaitingLine(t *testing.T) {
	m, x := r5ExitManager(t)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" && s.Pending == 0 })
	failure := errors.New("synthetic network failure")
	x.set(true, failure)
	later := time.Now().Add(MeRefreshInterval + time.Second)
	m.mu.Lock()
	m.now = func() time.Time { return later }
	m.mu.Unlock()
	calls := strings.Count(x.seen(), "me")
	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(Status) bool { return strings.Count(x.seen(), "me") > calls })
	if s := waitStatus(t, m, func(s Status) bool { return !s.Busy }); s.Message != failure.Error() {
		t.Fatalf("setup: refresh failure not shown: %+v", s)
	}
	x.set(true, nil)
	if officer, err := m.Officer(context.Background()); err != nil || !officer {
		t.Fatalf("setup: Officer: %v %v", officer, err)
	}
	// The worker's next /me finds the link changed (its answer is dropped),
	// and every later /me answers off.
	x.script(func() {
		x.gen.Add(1)
		x.set(false, nil)
	})
	_, in := foundInput(t, []byte("synthetic r7 relink off removal\n"))
	now := time.Now()
	if err := os.Chtimes(in.Path, now, now); err != nil {
		t.Fatal(err)
	}
	r5Queue(t, m, in)
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	r5Wakes(t, m)
	s := m.Status()
	t.Logf("after relink and off: %+v calls=%s", s, x.seen())
	if s.Pending != 0 || s.Message != toggleLinked || strings.Contains(x.seen(), "raw") {
		t.Fatalf("empty queue after the off removal: %+v, want %q", s, toggleLinked)
	}
}
