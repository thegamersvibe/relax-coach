package upload

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestZZR4StillBlocked(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	f.set(true, &Refusal{Status: 403, Code: "blocked"})
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy })
	at := time.Now()
	recoveryRefresh(t, m, f, at)
	f.set(false, nil)
	recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
	workerDrained(t, m)
	s := recoveryRefresh(t, m, f, at.Add(2*MeRefreshInterval+2*time.Second))
	if s.Pending != 0 || s.Message == "The site has blocked this account." {
		t.Fatalf("pending=%d message=%q pack=%q calls=%s", s.Pending, s.Message, s.PackMessage, f.seen())
	}
}

func TestZZR4FoundOff(t *testing.T) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, in := foundInput(t, []byte("synthetic r4 found\n"))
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
	f.set(true, &Refusal{Status: 403, Code: "blocked"})
	recoveryRefresh(t, m, f, at)
	f.set(false, nil)
	recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
	workerDrained(t, m)
	s := m.Status()
	if s.Pending == 0 && s.Message == errSourceBusy.Error() {
		t.Fatalf("job removed but quiet-wait line kept: %+v calls=%s", s, f.seen())
	}
}
