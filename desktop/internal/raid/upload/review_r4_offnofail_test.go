package upload

import (
	"context"
	"os"
	"testing"
	"time"
)

// Same as TestZZR4FoundOff but WITHOUT the failed /me: a plain Retry
// refresh answers off while the upload-only job waits for a quiet file.
func TestReviewR4FoundOffNoFailure(t *testing.T) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, in := foundInput(t, []byte("synthetic r4 found nofail\n"))
	at := time.Now()
	if err := os.Chtimes(in.Path, at, at); err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return at }
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
	f.set(false, nil)
	recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
	workerDrained(t, m)
	s := m.Status()
	t.Logf("status after off refresh: pending=%d message=%q pack=%q calls=%s", s.Pending, s.Message, s.PackMessage, f.seen())
	if s.Pending == 0 && s.Message == errSourceBusy.Error() {
		t.Fatalf("job removed but quiet-wait line kept: %+v calls=%s", s, f.seen())
	}
}
