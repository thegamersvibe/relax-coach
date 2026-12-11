package upload

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type heldIdentityCompletion struct {
	*Client
	entered, release chan struct{}
	hold             sync.Once
}

func (c *heldIdentityCompletion) Me(ctx context.Context) (Identity, error) {
	identity, err := c.Client.Me(ctx)
	// Hold after the concrete client settles, covering a relink between the
	// successful/failed Me return and the manager's completion bookkeeping.
	c.hold.Do(func() {
		close(c.entered)
		select {
		case <-c.release:
		case <-ctx.Done():
		}
	})
	return identity, err
}

func TestManagerIdentityOldCompletionCannotBackoffNewLink(t *testing.T) {
	for _, oldFails := range []bool{false, true} {
		for _, sameToken := range []bool{false, true} {
			t.Run(fmt.Sprintf("old-failure=%t/same-token=%t", oldFails, sameToken), func(t *testing.T) {
				var calls atomic.Int32
				checked := make(chan struct{}, 1)
				c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
					call := calls.Add(1)
					if call > 1 {
						checked <- struct{}{}
					}
					if call == 1 && !oldFails {
						reply(w, 200, Identity{Role: "officer", IsOfficer: true})
					} else {
						reply(w, 403, map[string]string{"error": "blocked"})
					}
				})
				if err := c.saveToken(testToken); err != nil {
					t.Fatal(err)
				}
				held := &heldIdentityCompletion{Client: c, entered: make(chan struct{}), release: make(chan struct{})}
				m, err := NewManager(c.dir, held)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(m.Close)
				now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
				m.now = func() time.Time { return now }
				if err := m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
				m.RequestIdentity()
				before := m.Status().Revision
				m.Start()
				awaitIdentityRequest(t, held.entered)
				token := testToken
				if !sameToken {
					token = "synthetic-new-link"
				}
				if err := c.saveToken(token); err != nil {
					t.Fatal(err)
				}
				m.RequestIdentity() // observe the new generation before old completion
				close(held.release)
				awaitIdentityRequest(t, checked)
				waitStatus(t, m, func(s Status) bool { return s.Revision >= before+4 && !s.Busy })
				m.mu.Lock()
				delay, deadline := m.identityRetryDelay, m.identityRetryAfter
				m.mu.Unlock()
				if calls.Load() != 2 || delay != time.Minute || !deadline.Equal(now.Add(time.Minute)) {
					t.Fatalf("old completion changed new-link retry: calls=%d delay=%s deadline=%s", calls.Load(), delay, deadline)
				}
			})
		}
	}
}

func TestManagerIdentityRelinkResetsBackoff(t *testing.T) {
	for _, off := range []bool{false, true} {
		for _, failures := range []int{1, 6} {
			for _, mode := range []string{"new-token", "same-token", "unlink-relink"} {
				t.Run(fmt.Sprintf("off=%t/failures=%d/%s", off, failures, mode), func(t *testing.T) {
					var calls atomic.Int32
					var recovered atomic.Bool
					checked := make(chan struct{}, 1)
					c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path == "/synthetic-revoke" {
							reply(w, 401, map[string]string{"error": "revoked"})
							return
						}
						calls.Add(1)
						if recovered.Load() {
							select {
							case checked <- struct{}{}:
							default:
							}
							reply(w, 200, Identity{Role: "officer", IsOfficer: true})
						} else {
							reply(w, 403, map[string]string{"error": "blocked"})
						}
					})
					if err := c.saveToken(testToken); err != nil {
						t.Fatal(err)
					}
					m, err := NewManager(c.dir, c)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(m.Close)
					now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
					m.now = func() time.Time { return now } // advanced only under m.mu
					if off {
						if err := m.SetEnabled(false); err != nil {
							t.Fatal(err)
						}
					}
					m.RequestIdentity()
					before := m.Status().Revision
					m.Start()
					for attempt := 0; attempt < failures; attempt++ {
						waitStatus(t, m, func(s Status) bool { return s.Revision >= before+2 && !s.Busy })
						if calls.Load() != int32(attempt+1) {
							t.Fatalf("failure %d: requests=%d", attempt+1, calls.Load())
						}
						if attempt+1 < failures {
							m.mu.Lock()
							now = m.identityRetryAfter
							before = m.status.Revision
							m.mu.Unlock()
							m.Wake()
						}
					}
					m.mu.Lock()
					delay := m.identityRetryDelay
					m.mu.Unlock()
					if want := map[int]time.Duration{1: time.Minute, 6: 30 * time.Minute}[failures]; delay != want {
						t.Fatalf("setup delay=%s, want %s", delay, want)
					}
					if mode == "unlink-relink" {
						if err := c.request(context.Background(), "GET", "/synthetic-revoke", nil, nil, true, false); err == nil {
							t.Fatal("current-link rejection succeeded")
						}
						if m.Status().Linked {
							t.Fatal("rejected link remained linked")
						}
					}
					token := testToken
					if mode == "new-token" {
						token = "synthetic-new-link"
					}
					recovered.Store(true)
					if err := c.saveToken(token); err != nil {
						t.Fatal(err)
					}
					if off {
						m.RequestIdentity()
					} else {
						m.Wake()
					}
					// Do not poll Status: the worker/request path must detect the new
					// generation itself, without advancing the failed link's clock.
					awaitIdentityRequest(t, checked)
					s := waitStatus(t, m, func(s Status) bool { return s.IsOfficer && !s.Busy })
					if calls.Load() != int32(failures+1) || s.Enabled == off {
						t.Fatalf("relink requests=%d status=%+v", calls.Load(), s)
					}
				})
			}
		}
	}
}
