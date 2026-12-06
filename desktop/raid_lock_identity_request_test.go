package main

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Challenge the bridge predicate independently of Manager's unlinked clearing.
func TestRaidSiteOfficerRequiresLinkedStatus(t *testing.T) {
	for _, role := range []string{"officer", "admin"} {
		status := upload.Status{Role: role, IsOfficer: true}
		if raidSiteOfficerStatus(status) {
			t.Fatal("unlinked status granted site admission")
		}
		status.Linked = true
		if !raidSiteOfficerStatus(status) {
			t.Fatal("linked officer status refused")
		}
	}
}

func TestRaidSiteOfficerUploadsOff(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var calls atomic.Int32
	a, b, _, _, _ := raidIdentityApp(t, false, func(r *http.Request) {
		if r.URL.Path == "/api/companion/me" {
			if r.Method != http.MethodGet {
				t.Error("identity check was not read-only")
			}
			if calls.Add(1) == 1 {
				close(entered)
				<-release
			}
		}
	})
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	m := b.services.uploads
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	m.Start()
	// The shared admission path schedules a check without blocking the UI.
	if _, err := b.Call("raidPage", nil); err == nil {
		t.Fatal("unverified identity admitted")
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Raids did not request identity with uploads off")
	}
	for range 5 {
		assertRaidAdmission(t, a, b, false, false)
	}
	once.Do(func() { close(release) })
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := m.Status(); s.IsOfficer && !s.Busy {
			break
		}
		time.Sleep(time.Millisecond)
	}
	assertRaidAdmission(t, a, b, true, false)
	for range 5 {
		m.Wake()
		assertRaidAdmission(t, a, b, true, false)
	}
	if s := m.Status(); s.Enabled || s.Pending != 0 || calls.Load() != 1 {
		t.Fatalf("identity-only admission changed uploads or repeated /me: calls=%d status=%+v", calls.Load(), s)
	}
}
