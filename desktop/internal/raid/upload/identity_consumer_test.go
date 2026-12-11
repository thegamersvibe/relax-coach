package upload

import (
	"context"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type fallbackIdentityTransport struct {
	testTransport
	link atomic.Bool
}

func (f *fallbackIdentityTransport) Linked() bool { return f.link.Load() }
func (f *fallbackIdentityTransport) Me(context.Context) (Identity, error) {
	return Identity{Role: "officer", IsOfficer: true}, nil
}

func TestManagerSessionIdentityFallbackUnlinked(t *testing.T) {
	f := &fallbackIdentityTransport{}
	f.link.Store(true)
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.IsOfficer && !s.Busy })
	f.link.Store(false)
	if s := m.Status(); s.Linked || s.Role != "" || s.IsOfficer {
		t.Fatalf("fallback retained an unlinked identity: %+v", s)
	}
}

func TestManagerSessionIdentityEnqueueReadsCurrentReply(t *testing.T) {
	for _, nextOfficer := range []bool{false, true} {
		t.Run(map[bool]string{false: "demoted", true: "promoted"}[nextOfficer], func(t *testing.T) {
			var officer atomic.Bool
			officer.Store(!nextOfficer)
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				reply(w, 200, Identity{Role: map[bool]string{false: "member", true: "officer"}[officer.Load()], IsOfficer: officer.Load()})
			})
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if _, err := c.Me(context.Background()); err != nil {
				t.Fatal(err)
			}
			if m.Status().IsOfficer != !nextOfficer {
				t.Fatal("initial identity did not reach the manager")
			}
			officer.Store(nextOfficer)
			if _, err := c.Me(context.Background()); err != nil {
				t.Fatal(err)
			}
			// No Status or worker call may synchronize before Enqueue.
			if err := m.Enqueue(queuedPackInput(t)); err != nil {
				t.Fatal(err)
			}
			files, err := filepath.Glob(filepath.Join(c.dir, "pack-*.json"))
			if err != nil || (len(files) != 0) != nextOfficer {
				t.Fatalf("pack staging used stale identity: packs=%d officer=%t err=%v", len(files), nextOfficer, err)
			}
		})
	}
}

func TestManagerSessionIdentityLoopDetectsRelinkWithoutStatus(t *testing.T) {
	checked := make(chan struct{})
	var calls atomic.Int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 2 {
			close(checked)
		}
		reply(w, 200, Identity{Role: "officer", IsOfficer: true})
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Me(context.Background()); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !m.Status().IsOfficer {
		t.Fatal("initial officer identity missing")
	}
	if err := c.saveToken("synthetic-new-link"); err != nil {
		t.Fatal(err)
	}
	m.Start()
	// Waiting on Status would repair the stale cache and mask loop_no_sync.
	awaitIdentityRequest(t, checked)
	waitStatus(t, m, func(s Status) bool { return s.IsOfficer && !s.Busy })
	if calls.Load() != 2 {
		t.Fatal("new link was not checked exactly once")
	}
}
