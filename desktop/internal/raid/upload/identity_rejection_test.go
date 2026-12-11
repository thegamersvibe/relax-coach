package upload

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func awaitIdentityRequest(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("identity request did not settle")
	}
}

func TestIdentityLateUnauthorizedBoundToSentLink(t *testing.T) {
	for _, mode := range []string{"current", "different-token", "same-token", "ABA"} {
		t.Run(mode, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			var calls atomic.Int32
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 2 {
					close(entered)
					<-release
					reply(w, 401, map[string]string{"error": "revoked"})
					return
				}
				reply(w, 200, Identity{Role: "officer", IsOfficer: true})
			})
			t.Cleanup(func() { once.Do(func() { close(release) }) })
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Me(context.Background()); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				// A control request must clear the client session itself; no Me
				// completion or Manager.Status may mask a missing rejection clear.
				done <- c.request(context.Background(), "GET", "/api/companion/me", nil, nil, true, false)
			}()
			awaitIdentityRequest(t, entered)
			if mode != "current" {
				token := testToken
				if mode != "same-token" {
					token = "synthetic-new-link"
				}
				if err := c.saveToken(token); err != nil {
					t.Fatal(err)
				}
				if mode == "ABA" {
					if err := c.saveToken(testToken); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := c.Me(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			once.Do(func() { close(release) })
			if err := <-done; err == nil {
				t.Fatal("401 was accepted")
			}
			identity, linked := c.SessionIdentity()
			_, fileErr := os.Stat(filepath.Join(c.dir, "device-token"))
			if mode == "current" {
				if linked || identity != (Identity{}) || !os.IsNotExist(fileErr) {
					t.Fatalf("current 401 did not clear link/session/file: linked=%t identity=%+v fileErr=%v", linked, identity, fileErr)
				}
			} else if !linked || identity != (Identity{Role: "officer", IsOfficer: true}) || fileErr != nil {
				t.Fatalf("old 401 revoked newer link/session/file: linked=%t identity=%+v fileErr=%v", linked, identity, fileErr)
			}
		})
	}
}

func TestIdentityRejectedLinkDiscardsHeldSuccess(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var calls atomic.Int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			reply(w, 200, Identity{Role: "officer", IsOfficer: true})
		} else {
			reply(w, 401, map[string]string{"error": "revoked"})
		}
	})
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := c.Me(context.Background()); done <- err }()
	awaitIdentityRequest(t, entered)
	if err := c.request(context.Background(), "GET", "/api/companion/me", nil, nil, true, false); err == nil {
		t.Fatal("current 401 was accepted")
	}
	once.Do(func() { close(release) })
	if err := <-done; err == nil {
		t.Fatal("held identity succeeded after its link was rejected")
	}
	if identity, linked := c.SessionIdentity(); linked || identity != (Identity{}) {
		t.Fatal("held identity revived rejected link")
	}
}

func TestIdentityUnauthorizedUsesRetrySendGeneration(t *testing.T) {
	var calls atomic.Int32
	var c *Client
	c, _ = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			if err := c.saveToken(testToken); err != nil {
				t.Error(err)
			}
			reply(w, 503, map[string]string{"error": "unavailable"})
			return
		}
		reply(w, 401, map[string]string{"error": "revoked"})
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	_, err := c.Me(context.Background())
	if err == nil || calls.Load() != 2 || c.Linked() {
		t.Fatalf("retry's current-link 401 ignored: err=%v calls=%d linked=%t", err, calls.Load(), c.Linked())
	}
}
