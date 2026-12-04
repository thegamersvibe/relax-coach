package upload

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestR2OpinionGrowingHeadQueue(t *testing.T) {
	f := &testTransport{linked: true}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	a := rawInput(t, []byte("Invented growing log\n"))
	b := rawInput(t, []byte("Invented closed log\n"))
	now := time.Now()
	if err := os.Chtimes(a.Path, now, now); err != nil {
		t.Fatal(err)
	}
	if err := m.Enqueue(a); err != nil {
		t.Fatal(err)
	}
	if err := m.Enqueue(b); err != nil {
		t.Fatal(err)
	}
	m.Start()
	time.Sleep(100 * time.Millisecond)
	for range 3 {
		m.Wake()
		time.Sleep(30 * time.Millisecond)
	}
	calls := f.seen()
	t.Logf("growing head: calls=%s pending=%d message=%q", calls, m.Status().Pending, m.Status().Message)
	if !strings.Contains(calls, "raw") {
		t.Errorf("ready second job remains behind an actively written first log")
	}
	if m.Status().Pending != 1 || strings.Count(calls, "raw") != 1 || strings.Contains(calls, "abandon") {
		t.Fatalf("quiet deferral lost a job or retired it: %s %+v", calls, m.Status())
	}
	m.Close()
	next, err := NewManager(m.dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if next.Status().Pending != 1 {
		t.Fatal("deferred log did not survive reopen")
	}
	next.mu.Lock()
	deferred := next.state.Jobs[0]
	next.mu.Unlock()
	if deferred.Stopped || deferred.Failures != 0 || deferred.RetryAfter.IsZero() {
		t.Fatal("quiet wait became a failed attempt")
	}
	past := time.Now().Add(-2 * QuietPeriod)
	if err := os.Chtimes(a.Path, past, past); err != nil {
		t.Fatal(err)
	}
	future := deferred.RetryAfter.Add(time.Second)
	next.now = func() time.Time { return future }
	next.Start()
	waitStatus(t, next, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if strings.Count(f.seen(), "raw") != 2 || strings.Contains(f.seen(), "abandon") {
		t.Fatal("deferred log did not complete", f.seen())
	}
}
