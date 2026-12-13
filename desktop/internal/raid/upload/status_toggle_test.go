package upload

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const toggleLinked = "Linked to relaxbro.app. Finished logs upload when a written night file is available."
const toggleOff = "Uploads are off. Local combat logs are kept."

type toggleUnlinkedTransport struct{ *siteTransport }

func (f toggleUnlinkedTransport) Linked() bool       { return false }
func (f toggleUnlinkedTransport) LinkNotice() string { return "Synthetic link expired." }

func TestStatusToggleLinkNoticePrecedence(t *testing.T) {
	f := toggleUnlinkedTransport{newSiteTransport(true)}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for _, enabled := range []bool{false, true} {
		if err := m.SetEnabled(enabled); err != nil {
			t.Fatal(err)
		}
		if s := m.Status(); s.Message != f.LinkNotice() {
			t.Fatalf("settings hid link notice: %+v", s)
		}
	}
}

func TestStatusToggleIdle(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "live"}[live], func(t *testing.T) {
			f := newSiteTransport(true)
			m, err := newManager(t.TempDir(), f, live)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" })
			calls := f.seen()
			for range 2 {
				if err := m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			workerDrained(t, m)
			if s := m.Status(); s.Enabled || s.Message != toggleOff {
				t.Fatalf("off: %+v", s)
			}
			if err := m.SetEnabled(true); err != nil {
				t.Fatal(err)
			}
			workerDrained(t, m)
			if s := m.Status(); !s.Enabled || s.Message != toggleLinked {
				t.Errorf("enabled retains disabled notice: %+v", s)
			}
			if f.seen() != calls {
				t.Fatal("toggle added /me traffic")
			}
			if live {
				s := recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second))
				if s.Message != toggleLinked {
					t.Fatalf("successful /me retains disabled notice: %+v", s)
				}
			} else {
				if err := m.Retry(); err != nil {
					t.Fatal(err)
				}
				workerDrained(t, m)
				if f.seen() != calls {
					t.Fatal("default Retry added /me")
				}
			}
		})
	}
}

func TestStatusToggleRefusalRecovery(t *testing.T) {
	failure := &Refusal{Status: 403, Code: "blocked"}
	m, _, at := refreshOnlyFailure(t, failure)
	f := m.transport.(*siteTransport)
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	workerDrained(t, m)
	if err := m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	workerDrained(t, m)
	if s := m.Status(); s.Message != failure.Error() {
		t.Fatalf("toggle lost refusal owner: %+v", s)
	}
	f.set(true, nil)
	if s := recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second)); s.Message != toggleLinked {
		t.Fatalf("refusal not recovered: %+v", s)
	}
}

// Publish through the real progress callback. Identical text is deliberately a
// different owner: string comparison alone cannot recognize this transition.
func TestStatusToggleNewerNotice(t *testing.T) {
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}
	for _, sameText := range []bool{false, true} {
		t.Run(map[bool]string{false: "different", true: "same"}[sameText], func(t *testing.T) {
			failure := errors.New("synthetic refresh failure")
			if sameText {
				failure = errors.New(progress.text())
			}
			m, _, at := refreshOnlyFailure(t, failure)
			m.mu.Lock()
			m.activeID = "synthetic-progress"
			m.mu.Unlock()
			ctx := m.progressContext(context.Background(), "synthetic-progress")
			ctx.Value(finishProgressKey{}).(func(FinishProgress))(progress)
			m.mu.Lock()
			m.activeID = ""
			m.mu.Unlock()
			f := m.transport.(*siteTransport)
			f.set(true, nil)
			// r7: progress is shown only while its transfer runs; this one
			// ended, so recovery shows the empty queue's line (was: kept).
			if s := recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second)); s.Message != toggleLinked {
				t.Fatalf("stale progress or failure after recovery: %+v", s)
			}
		})
	}
}

func TestStatusToggleQuotaSaveRecovery(t *testing.T) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" })
	// A regular file as the state directory forces persistence failure without
	// platform-dependent chmod permissions or real credentials.
	bad := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(bad, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	original := m.dir
	m.dir = bad
	m.mu.Unlock()
	f.set(true, &Refusal{Status: 429, Code: "quota_exceeded"})
	at := time.Now().Add(MeRefreshInterval + time.Second)
	m.mu.Lock()
	m.now = func() time.Time { return at }
	m.mu.Unlock()
	callsBefore := strings.Count(f.seen(), "me")
	m.Wake() // Retry persists first; exercise the worker's quota save instead.
	waitStatus(t, m, func(Status) bool { return strings.Count(f.seen(), "me") > callsBefore })
	waitStatus(t, m, func(s Status) bool { return !s.Busy })
	m.mu.Lock()
	until := m.state.QuotaUntil
	underlying := r7UnderlyingLocked(m)
	m.dir = original
	m.mu.Unlock()
	if !strings.Contains(underlying, "Could not save") || !until.After(at) {
		t.Fatalf("quota persistence failure not exercised: %q", underlying)
	}
	calls := f.seen()
	m.Wake()
	workerDrained(t, m)
	if f.seen() != calls || m.Status().Message != QuotaNotice {
		t.Fatal("quota gate bypassed")
	}
	f.set(true, nil)
	if s := recoveryRefresh(t, m, f, until.Add(time.Second)); s.Message != toggleLinked {
		t.Fatalf("quota failure owner survived recovery: %+v", s)
	}
}

func TestStatusTogglePendingExpiry(t *testing.T) {
	for _, tc := range []struct {
		name         string
		found, newer bool
	}{
		{"scored", false, false}, {"upload-only", true, false},
		{"scored-newer", false, true}, {"upload-only-newer", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found := tc.found
			f := newSiteTransport(true)
			m, err := newManager(t.TempDir(), f, true)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if _, err := m.Officer(context.Background()); err != nil {
				t.Fatal(err)
			}
			in := rawInput(t, []byte("synthetic toggle pending\n"))
			if found {
				_, in = foundInput(t, []byte("synthetic toggle pending\n"))
			}
			at := time.Now()
			if err := os.Chtimes(in.Path, at, at); err != nil {
				t.Fatal(err)
			}
			m.now = func() time.Time { return at }
			if err := m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
			before := queuedJobs(t, m.dir)
			for range 2 {
				if err := m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			workerDrained(t, m)
			if err := m.SetEnabled(true); err != nil {
				t.Fatal(err)
			}
			workerDrained(t, m)
			if s := m.Status(); s.Message != errSourceBusy.Error() {
				t.Errorf("toggle lost waiting line: %+v", s)
			}
			f.set(true, &Refusal{Status: 403, Code: "blocked"})
			recoveryRefresh(t, m, f, at)
			want := errSourceBusy.Error()
			if tc.newer {
				progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}
				m.mu.Lock()
				m.activeID = "synthetic-progress"
				m.mu.Unlock()
				ctx := m.progressContext(context.Background(), "synthetic-progress")
				ctx.Value(finishProgressKey{}).(func(FinishProgress))(progress)
				m.mu.Lock()
				m.activeID = ""
				m.mu.Unlock()
				// r7: the ended transfer's progress goes; want stays the
				// queue's waiting line (was: the progress line kept).
			}
			f.set(true, nil)
			s := recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
			if s.Pending != 1 || s.Message != want || strings.Contains(f.seen(), "raw") {
				t.Errorf("recovery lost waiting line/sent early: %+v calls=%s", s, f.seen())
			}
			if after := queuedJobs(t, m.dir); !reflect.DeepEqual(before.Jobs, after.Jobs) {
				t.Fatal("status transitions changed job/deadline")
			}
			past := time.Now().Add(-2 * QuietPeriod)
			if err := os.Chtimes(in.Path, past, past); err != nil {
				t.Fatal(err)
			}
			later := before.Jobs[0].RetryAfter.Add(time.Second)
			m.mu.Lock()
			m.now = func() time.Time { return later }
			m.mu.Unlock()
			m.Wake()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Wake()
			workerDrained(t, m)
			if strings.Count(f.seen(), "raw") != 1 || strings.Contains(f.seen(), "abandon") {
				t.Fatalf("expiry did not send once: %s", f.seen())
			}
		})
	}
}
