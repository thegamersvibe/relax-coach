package upload

import (
	"strings"
	"testing"
	"time"
)

// A pass that runs only for the Wake/Retry /me refresh (nothing queued, the
// role known) keeps the status line only when that /me answered. A failed
// refresh goes through the normal error handling: its message, the quota
// gate (QuotaUntil) and the backoff.
//
// The refresh-only pass exists only with the switch on (refreshLocked), so
// these managers are built with the switch on (newManager(..., true)); the
// tests do not depend on the build tag and run in the default build and with
// -tags serverscoringlive alike.

// refreshOnlyFailure links an officer with the site on and nothing queued,
// lets the first pass learn the role, then makes the next /me fail with
// meErr, moves the clock past MeRefreshInterval and presses Retry. It returns
// the settled status and the clock the refresh ran at.
func refreshOnlyFailure(t *testing.T, meErr error) (*Manager, Status, time.Time) {
	t.Helper()
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" && s.Pending == 0 })
	f.set(true, meErr)
	m.mu.Lock()
	later := time.Now().Add(MeRefreshInterval + time.Second)
	m.now = func() time.Time { return later }
	m.mu.Unlock()
	calls := strings.Count(f.seen(), "me")
	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	// Busy is set before the /me is asked and cleared, under the same lock,
	// with the pass's status: a new /me seen and then !Busy is the refresh
	// pass's final status.
	waitStatus(t, m, func(Status) bool { return strings.Count(f.seen(), "me") > calls })
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy })
	return m, s, later
}

// buiden's probe on #192: a refresh-only /me answered 429 quota_exceeded
// pauses the whole queue (UPLOAD.md) and says so, as before #192.
func TestRefreshOnlyQuotaPausesQueue(t *testing.T) {
	m, s, later := refreshOnlyFailure(t, &Refusal{Status: 429, Code: "quota_exceeded"})
	if s.Message != QuotaNotice {
		t.Fatalf("refresh-only quota refusal: message %q, want %q", s.Message, QuotaNotice)
	}
	m.mu.Lock()
	until := m.state.QuotaUntil
	m.mu.Unlock()
	if !until.After(later) {
		t.Fatalf("refresh-only quota refusal did not pause the queue: QuotaUntil=%v (refresh at %v)", until, later)
	}
}

// An actionable refusal of a refresh-only /me shows its user message instead
// of the last pass's line.
func TestRefreshOnlyRefusalShowsMessage(t *testing.T) {
	for _, code := range []string{"not_member", "blocked"} {
		t.Run(code, func(t *testing.T) {
			_, s, _ := refreshOnlyFailure(t, &Refusal{Status: 403, Code: code})
			if want := refusalText(code); s.Message != want {
				t.Fatalf("refresh-only 403 %s: message %q, want %q", code, s.Message, want)
			}
		})
	}
}
