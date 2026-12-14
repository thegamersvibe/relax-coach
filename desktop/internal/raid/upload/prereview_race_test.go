package upload

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Pre-review findings (1.9.8): send-time races between the worker's /me and
// a newer answer, and status text that must match what happened to the job.

// An unknown site switch holds the upload-only job; the status must not say
// it was removed.
func TestUnknownSiteHoldDoesNotClaimRemoval(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	f.answer(Identity{Role: "officer", IsOfficer: true})
	f.reset()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") })
	if s.Pending != 1 || s.PackMessage != "" {
		t.Fatalf("unknown must hold the job without a removal notice: %+v", s)
	}
	if strings.Contains(s.Message, "removed") {
		t.Fatalf("held job, status claims removal: %q", s.Message)
	}
}

// The site answers off (seen by another /me) while the upload-only job's raw
// transfer runs: the job leaves the queue with the removal notice and the
// Score on this PC log, never silently.
func TestSiteOffDuringActiveRawRemovesWithNotice(t *testing.T) {
	f := newSiteTransport(true)
	f.hold = make(chan struct{})
	f.entered = make(chan struct{})
	m, _ := queueOnSite(t, f)
	defer m.Close()
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("raw transfer did not start")
	}
	// Release the fake only at the end: the stop must come from the
	// cancelled transfer, never from the fake finishing first.
	defer close(f.hold)
	f.set(false, nil)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.ServerScoring() {
		t.Fatal("off answer not learned")
	}
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if s.PackMessage != UploadOnlySiteOffRemoved || s.RemovedLog == "" || s.Message != UploadOnlySiteOffRemoved {
		t.Fatalf("switch off during the transfer: %+v", s)
	}
}

// An older /me that finishes after a newer one leaving the member set must not
// restore the officer role: answers apply in request order.
func TestStaleMeDoesNotUndoDemotion(t *testing.T) {
	f := newSiteTransport(true)
	f.hold = make(chan struct{})
	f.entered = make(chan struct{})
	m, _ := queueOnSite(t, f)
	defer m.Close()
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("raw transfer did not start")
	}
	defer close(f.hold)
	f.answer(Identity{Role: "raider", ServerScoring: true})
	if officer, err := m.Officer(context.Background()); err != nil || officer {
		t.Fatalf("demotion not observed: %v %v", officer, err)
	}
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if s.Role != "raider" || s.IsOfficer {
		t.Fatalf("an older /me restored the officer role: %+v", s)
	}
}

// Idle with an empty queue, Wake re-reads /me once MeRefreshInterval passed
// since the last one (never sooner: Wake does not bypass cooldowns), so
// Upload log appears once the site turns its switch on.
func TestIdleWakeRefreshesSiteSwitch(t *testing.T) {
	f := newSiteTransport(false)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" })
	f.set(true, nil)
	calls := strings.Count(f.seen(), "me")
	m.Wake()
	time.Sleep(30 * time.Millisecond)
	if got := strings.Count(f.seen(), "me"); got != calls || m.ServerScoring() {
		t.Fatalf("Wake within the interval asked /me: %d -> %d", calls, got)
	}
	m.mu.Lock()
	later := time.Now().Add(MeRefreshInterval + time.Second)
	m.now = func() time.Time { return later }
	m.mu.Unlock()
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.ServerScoring })
	calls = strings.Count(f.seen(), "me")
	for i := 0; i < 3; i++ {
		m.Wake()
		time.Sleep(20 * time.Millisecond)
	}
	if got := strings.Count(f.seen(), "me"); got != calls {
		t.Fatalf("Wake within the refresh interval asked /me again: %d -> %d", calls, got)
	}
}
