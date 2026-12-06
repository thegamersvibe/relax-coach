package upload

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerIdentityFailureBackoff(t *testing.T) {
	for _, off := range []bool{false, true} {
		t.Run(map[bool]string{false: "uploads-on", true: "uploads-off"}[off], func(t *testing.T) {
			var calls, writes atomic.Int32
			var recovered atomic.Bool
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/companion/me" || r.Method != http.MethodGet {
					writes.Add(1)
				}
				calls.Add(1)
				if recovered.Load() {
					reply(w, 200, Identity{Role: "officer", IsOfficer: true})
				} else {
					reply(w, 503, map[string]string{"error": "unavailable"})
				}
			})
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			now := time.Now()
			m.now = func() time.Time { return now } // changed only under m.mu
			// A queued upload must remain untouched while the read-only check runs.
			if off {
				if err := m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
					t.Fatal(err)
				}
				if err := m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			m.RequestIdentity()
			before := m.Status().Revision
			m.Start()
			waitStatus(t, m, func(s Status) bool { return s.Revision >= before+2 && !s.Busy })
			if got := calls.Load(); got != 3 {
				t.Fatalf("initial request attempts=%d, want 3", got)
			}
			for round, advance := range []time.Duration{0, time.Minute, time.Minute, time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute} {
				m.mu.Lock()
				now = now.Add(advance)
				m.mu.Unlock()
				for range 5 {
					m.RequestIdentity()
					m.Wake()
					time.Sleep(20 * time.Millisecond)
				}
				want := []int32{3, 6, 6, 9, 12, 15, 18, 21, 24}[round]
				if got := calls.Load(); got != want {
					t.Fatalf("round %d: wakes bypassed identity backoff: requests=%d want=%d", round, got, want)
				}
			}
			recovered.Store(true)
			m.mu.Lock()
			now = now.Add(30 * time.Minute)
			m.mu.Unlock()
			m.Wake()
			s := waitStatus(t, m, func(s Status) bool { return s.IsOfficer && !s.Busy })
			if calls.Load() != 25 || writes.Load() != 0 || s.Enabled == off || (off && s.Pending != 1) {
				t.Fatalf("recovery changed uploads: requests=%d writes=%d status=%+v", calls.Load(), writes.Load(), s)
			}
			m.mu.Lock()
			requested, delay, deadline := m.identityRequested, m.identityRetryDelay, m.identityRetryAfter
			m.mu.Unlock()
			if requested || delay != 0 || !deadline.IsZero() {
				t.Fatalf("successful identity retained pending request/backoff: requested=%t delay=%s deadline=%s", requested, delay, deadline)
			}
			if off && s.Message != "Uploads are off. Local combat logs are kept." {
				t.Fatalf("read-only check entered upload completion: %q", s.Message)
			}
		})
	}
}

func TestManagerIdentityRequestScheduling(t *testing.T) {
	for _, state := range []string{"unlinked", "unknown", "officer", "member", "closed"} {
		t.Run(state, func(t *testing.T) {
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				reply(w, 200, Identity{Role: state, IsOfficer: state == "officer"})
			})
			if state != "unlinked" {
				if err := c.saveToken(testToken); err != nil {
					t.Fatal(err)
				}
			}
			if state == "officer" || state == "member" {
				if _, err := c.Me(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(m.Close)
			if state == "closed" {
				m.Close()
			}
			// Inspect admission before starting the worker: its independent
			// link/role gates must not mask an incorrectly latched request.
			for range 5 {
				m.RequestIdentity()
			}
			m.mu.Lock()
			requested, wakes := m.identityRequested, len(m.kick)
			m.mu.Unlock()
			want := state == "unknown"
			if requested != want || wakes != map[bool]int{false: 0, true: 1}[want] {
				t.Fatalf("request admission: requested=%t wakes=%d want=%t", requested, wakes, want)
			}
		})
	}
}

func TestManagerIdentityRequestUnlinkedOrClosed(t *testing.T) {
	f := &testTransport{}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	m.Start()
	m.RequestIdentity()
	m.Close()
	m.RequestIdentity()
	if f.seen() != "" {
		t.Fatal("identity request ran without a live link")
	}
}
