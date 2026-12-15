package upload

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Advance only the manager clock: the worker must finish the requested /me
// before assertions, and the real file's quiet period is controlled separately.
func recoveryRefresh(t *testing.T, m *Manager, f *siteTransport, at time.Time) Status {
	t.Helper()
	m.mu.Lock()
	m.now = func() time.Time { return at }
	m.mu.Unlock()
	calls := strings.Count(f.seen(), "me")
	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(Status) bool { return strings.Count(f.seen(), "me") > calls })
	return waitStatus(t, m, func(s Status) bool { return !s.Busy })
}

func TestRefreshRecoveryClearsFailure(t *testing.T) {
	for _, failure := range []error{
		&Refusal{Status: 403, Code: "blocked"},
		&Refusal{Status: 403, Code: "not_member"},
		&Refusal{Status: 429, Code: "quota_exceeded"},
		errors.New("synthetic network failure"),
	} {
		t.Run(failure.Error(), func(t *testing.T) {
			m, failed, at := refreshOnlyFailure(t, failure)
			if failed.Message != failure.Error() {
				t.Fatalf("failure not shown: %q", failed.Message)
			}
			f := m.transport.(*siteTransport)
			f.set(true, nil)
			m.mu.Lock()
			until := m.state.QuotaUntil
			m.mu.Unlock()
			if quotaExceeded(failure) {
				if !until.After(at) {
					t.Fatal("quota gate missing")
				}
				calls := strings.Count(f.seen(), "me")
				m.Wake()
				workerDrained(t, m)
				if s := m.Status(); s.Message != QuotaNotice || strings.Count(f.seen(), "me") != calls {
					t.Fatalf("recovery bypassed active quota: %+v", s)
				}
				at = until
			}
			s := recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
			if s.Message != "Linked to relaxbro.app. Finished logs upload when a written night file is available." || s.Pending != 0 || !s.ServerScoring || !s.IsOfficer {
				t.Fatalf("successful /me retained failure: %+v", s)
			}
		})
	}
}

func TestRefreshRecoveryPreservesPendingAndSendsAfterHold(t *testing.T) {
	for _, failure := range []error{nil, &Refusal{Status: 403, Code: "blocked"}, errors.New("synthetic network failure")} {
		name := "successful refresh"
		if failure != nil {
			name = failure.Error()
		}
		t.Run(name, func(t *testing.T) {
			f := newSiteTransport(true)
			m, err := newManager(t.TempDir(), f, true)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			in := rawInput(t, []byte("synthetic pending recovery\n"))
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
			f.set(true, failure)
			s := recoveryRefresh(t, m, f, at)
			if failure != nil {
				if s.Message != failure.Error() {
					t.Fatalf("pending refresh hid failure: %+v", s)
				}
				f.set(true, nil)
				s = recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
			}
			if s.Pending != 1 || s.Message != errSourceBusy.Error() || strings.Contains(f.seen(), "raw") {
				t.Errorf("refresh lost waiting status or sent early: %+v calls=%s", s, f.seen())
			}
			if after := queuedJobs(t, m.dir); !reflect.DeepEqual(before.Jobs, after.Jobs) {
				t.Fatal("refresh changed pending job or its deadline")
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
			s = waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if strings.Count(f.seen(), "raw") != 1 || strings.Contains(f.seen(), "abandon") || !strings.Contains(s.Message, "uploaded and confirmed") {
				t.Fatalf("held job did not send exactly once after deadline: %+v calls=%s", s, f.seen())
			}
		})
	}
}

func TestRefreshRecoveryPreservesSiteHeldStatus(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	failure := &Refusal{Status: 403, Code: "blocked"}
	f.set(true, failure)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == failure.Error() })
	f.answer(unknownSite)
	s := recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second))
	if s.Pending != 1 || s.Message != UploadOnlySiteHeld || strings.Contains(f.seen(), "raw") {
		t.Fatalf("successful unknown answer lost held status: %+v calls=%s", s, f.seen())
	}
}
