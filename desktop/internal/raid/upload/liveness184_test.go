package upload

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// malformedMe is the error the real client returns for a /me body it cannot
// read: not retryable, so it arms no backoff timer.
func malformedMe() error { return &Refusal{Status: 200, Code: "unexpected_response"} }

// staleFailMe holds the worker's first /me until the test releases it, then
// fails it as malformed; every later /me is the site's current answer.
type staleFailMe struct {
	*siteTransport
	once             sync.Once
	entered, release chan struct{}
}

func (f *staleFailMe) Me(ctx context.Context) (Identity, error) {
	first := false
	f.once.Do(func() { first = true })
	if !first {
		return f.siteTransport.Me(ctx)
	}
	f.add("me")
	close(f.entered)
	select {
	case <-f.release:
		return Identity{}, malformedMe()
	case <-ctx.Done():
		return Identity{}, ctx.Err()
	}
}

// settle polls the status for up to d and returns the last one.
func settle(m *Manager, d time.Duration, ready func(Status) bool) Status {
	deadline := time.Now().Add(d)
	for {
		s := m.Status()
		if ready(s) || time.Now().After(deadline) {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// #184 (1): the worker's own /me fails after a newer /me (Officer's) answered
// officer/on. The stale failure is not applied and must not decide the pass:
// the newest answer does, so the upload-only job goes out in that pass. No
// timer is armed (an hour's backoff), so nothing else can send it.
func TestUploadOnlySupersededMeFailureDoesNotDecide(t *testing.T) {
	base := newSiteTransport(true)
	m, _ := queueOnSite(t, base)
	defer m.Close()
	m.retryBase = time.Hour
	f := &staleFailMe{siteTransport: base, entered: make(chan struct{}), release: make(chan struct{})}
	m.transport = f
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("missing worker /me")
	}
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("newer officer/on answer: %t %v", ok, err)
	}
	close(f.release)
	s := settle(m, 2*time.Second, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if s.Pending != 0 || !strings.Contains(base.seen(), "raw") {
		t.Fatalf("role=%s on=%t pending=%d calls=%s message=%q", s.Role, s.ServerScoring, s.Pending, base.seen(), s.Message)
	}
}

// #184 (1): clicking upload again for a queued, unchanged log (a duplicate
// enqueue) wakes the worker, so a job left by a non-retryable failure (no
// timer armed) is tried again instead of waiting for a manual Retry.
func TestDuplicateEnqueueWakesWorker(t *testing.T) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.retryBase = time.Hour
	siteAnswered(t, m)
	in := rawInput(t, []byte("synthetic\n"))
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	f.set(true, malformedMe())
	m.Start()
	waitStatus(t, m, func(s Status) bool {
		return !s.Busy && strings.Contains(f.seen(), "me") && strings.Contains(s.Message, "unexpected response")
	})
	f.set(true, nil)
	f.reset()
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	s := settle(m, 2*time.Second, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if s.Pending != 0 || !strings.Contains(f.seen(), "raw") {
		t.Fatalf("duplicate enqueue did not wake the worker: pending=%d calls=%q message=%q", s.Pending, f.seen(), s.Message)
	}
}

// #184 (2): a job held by a failed /me (site unknown, no timer: malformed is
// not retryable, and the backoff is an hour) goes out once a fresh /me
// (Officer's) answers officer/on: the unknown -> on answer wakes the worker.
func TestUploadOnlyFreshOnWakesHeldJob(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	m.retryBase = time.Hour
	f.set(true, malformedMe())
	f.reset()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") && !s.ServerScoring })
	f.set(true, nil)
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("officer/on answer: %t %v", ok, err)
	}
	s := settle(m, 2*time.Second, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if s.Pending != 0 || !strings.Contains(f.seen(), "raw") {
		t.Fatalf("pending=%d busy=%t calls=%s message=%q", s.Pending, s.Busy, f.seen(), s.Message)
	}
}

// #184 (not blocking): a held upload-only job whose worker /me fails offline
// (retryable) waits for its backoff: ordinary Wake calls in the first second
// of a one-minute backoff do not ask /me again.
func TestUploadOnlyOfflineMeWakeBackoff(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	f.set(true, &Refusal{Code: "network"})
	f.reset()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") })
	n := strings.Count(f.seen(), "me")
	for i := 0; i < 5; i++ {
		m.Wake()
		time.Sleep(25 * time.Millisecond)
	}
	if after := strings.Count(f.seen(), "me"); after > n {
		t.Fatalf("ordinary wakes in first second of 1-minute backoff after an offline /me: /me %d -> %d", n, after)
	}
	if s := m.Status(); s.Pending != 1 || strings.Contains(f.seen(), "raw") {
		t.Fatalf("calls %s status %+v", f.seen(), s)
	}
}
