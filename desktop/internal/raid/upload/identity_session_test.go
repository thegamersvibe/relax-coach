package upload

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sessionOfficerManager(t *testing.T, handler http.HandlerFunc) (*Client, *Manager) {
	t.Helper()
	c, _ := testClient(t, handler)
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Role == "officer" && !s.Busy })
	return c, m
}

func TestManagerSessionIdentityLatestReply(t *testing.T) {
	for _, next := range []string{"member", "failure", "unlink", "relink"} {
		t.Run(next, func(t *testing.T) {
			var changed atomic.Bool
			c, m := sessionOfficerManager(t, func(w http.ResponseWriter, r *http.Request) {
				if !changed.Load() {
					reply(w, 200, Identity{Role: "officer", IsOfficer: true})
				} else if next == "failure" {
					reply(w, 503, map[string]string{"error": "unavailable"})
				} else {
					reply(w, 200, Identity{Role: "member"})
				}
			})
			changed.Store(true)
			switch next {
			case "unlink":
				c.rejectToken(testToken, c.linkGeneration)
			case "relink":
				// No intervening Status call: Linked alone cannot detect A -> B.
				if err := c.saveToken("synthetic-other-account"); err != nil {
					t.Fatal(err)
				}
			default:
				_, err := c.Me(context.Background())
				if (err != nil) != (next == "failure") {
					t.Fatalf("unexpected identity outcome: %v", err)
				}
			}
			s := m.Status()
			if s.IsOfficer || s.Role == "officer" {
				t.Fatalf("previous officer identity survived %s: %+v", next, s)
			}
			if s.Linked != (next != "unlink") {
				t.Fatal("wrong link projection")
			}
			if next == "relink" {
				m.Wake()
				waitStatus(t, m, func(s Status) bool { return s.Role == "member" && !s.Busy })
			}
		})
	}
}

func TestManagerSessionIdentityFailedFirstReply(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, 503, map[string]string{"error": "unavailable"})
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Revision >= 2 && !s.Busy })
	if s.IsOfficer || s.Role != "" {
		t.Fatal("failed identity supplied admission")
	}
}

func TestManagerSessionIdentityNeverRestoredFromDisk(t *testing.T) {
	c, m := sessionOfficerManager(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, Identity{Role: "officer", IsOfficer: true})
	})
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(c.dir, "upload-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(data)), "officer") || strings.Contains(strings.ToLower(string(data)), "identity") {
		t.Fatal("session identity persisted in upload state")
	}
	// Existing denial metadata has its own persisted identity. It is not a
	// reply received in the new app run and must never grant local admission.
	c.rememberNightDenial(testToken, &Refusal{Status: 403, Code: "forbidden"})
	reopened, err := NewClient(c.base, c.dir)
	if err != nil {
		t.Fatal(err)
	}
	next, err := NewManager(c.dir, reopened)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if s := next.Status(); !s.Linked || s.Role != "" || s.IsOfficer {
		t.Fatalf("disk identity granted a new run: %+v", s)
	}
}

func TestManagerSessionIdentityHeldReplyAcrossRelink(t *testing.T) {
	for _, sameToken := range []bool{false, true} {
		for _, oldFails := range []bool{false, true} {
			t.Run(strings.Join([]string{map[bool]string{false: "new-token", true: "same-token"}[sameToken], map[bool]string{false: "old-officer", true: "old-failure"}[oldFails]}, "/"), func(t *testing.T) {
				entered, release := make(chan struct{}), make(chan struct{})
				var calls atomic.Int32
				c, m := sessionOfficerManager(t, func(w http.ResponseWriter, r *http.Request) {
					if calls.Add(1) == 2 {
						close(entered)
						<-release
						if oldFails {
							reply(w, 403, map[string]string{"error": "blocked"})
						} else {
							reply(w, 200, Identity{Role: "officer", IsOfficer: true})
						}
						return
					}
					if calls.Load() > 2 && !oldFails {
						reply(w, 200, Identity{Role: "member"})
					} else {
						reply(w, 200, Identity{Role: "officer", IsOfficer: true})
					}
				})
				t.Cleanup(func() {
					select {
					case <-release:
					default:
						close(release)
					}
				})
				done := make(chan error, 1)
				go func() { _, err := c.Me(context.Background()); done <- err }()
				select {
				case <-entered:
				case <-time.After(3 * time.Second):
					t.Fatal("old identity request did not start")
				}
				token := "synthetic-other-account"
				if sameToken {
					token = testToken
				}
				if err := c.saveToken(token); err != nil {
					t.Fatal(err)
				}
				if _, err := c.Me(context.Background()); err != nil {
					t.Fatal(err)
				}
				close(release)
				if err := <-done; err == nil {
					t.Error("old-link identity reply was accepted")
				}
				s := m.Status()
				if s.IsOfficer != oldFails || s.Role != map[bool]string{false: "member", true: "officer"}[oldFails] {
					t.Fatalf("held reply changed the new account: %+v", s)
				}
			})
		}
	}
}
