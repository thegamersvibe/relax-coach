package upload

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// siteOfficerTransport answers /me with a programmable identity or failure
// and names its device link like a Client does (linkGeneration).
type siteOfficerTransport struct {
	testTransport
	mu2      sync.Mutex
	gen      uint64
	identity Identity
	meErr    error
}

func (f *siteOfficerTransport) linkGeneration() uint64 {
	f.mu2.Lock()
	defer f.mu2.Unlock()
	return f.gen
}
func (f *siteOfficerTransport) answer(identity Identity, err error) {
	f.mu2.Lock()
	defer f.mu2.Unlock()
	f.identity, f.meErr = identity, err
}
func (f *siteOfficerTransport) relink() { f.mu2.Lock(); f.gen++; f.mu2.Unlock() }
func (f *siteOfficerTransport) Me(context.Context) (Identity, error) {
	f.add("me")
	f.mu2.Lock()
	defer f.mu2.Unlock()
	return f.identity, f.meErr
}

func siteOfficerManager(t *testing.T) (*Manager, *siteOfficerTransport, *time.Time) {
	t.Helper()
	tr := &siteOfficerTransport{testTransport: testTransport{linked: true}, gen: 1}
	m, err := newManager(t.TempDir(), tr, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	return m, tr, &now
}

var siteOfficerID = Identity{Role: "officer", IsOfficer: true}

func siteAsk(t *testing.T, m *Manager) {
	t.Helper()
	_, _ = m.Officer(context.Background())
}

// A fresh officer or admin /me on the current link grants; a member does not.
func TestSiteOfficerNowFreshOfficer(t *testing.T) {
	for _, tc := range []struct {
		id   Identity
		want bool
	}{
		{siteOfficerID, true},
		{Identity{Role: "admin", IsOfficer: true}, true},
		{Identity{Role: "member"}, false},
		{Identity{Role: "member", IsOfficer: true}, false}, // both fields must say so
		{Identity{Role: "officer"}, false},
	} {
		m, tr, _ := siteOfficerManager(t)
		tr.answer(tc.id, nil)
		siteAsk(t, m)
		if got := m.SiteOfficerNow(2 * time.Minute); got != tc.want {
			t.Fatalf("%+v: SiteOfficerNow = %v, want %v", tc.id, got, tc.want)
		}
	}
}

// The F2 trap: a failed newer /me never grants, although Status keeps the
// last good officer answer.
func TestSiteOfficerNowFailedMeAfterOfficer(t *testing.T) {
	m, tr, _ := siteOfficerManager(t)
	tr.answer(siteOfficerID, nil)
	siteAsk(t, m)
	if !m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("fresh officer /me did not grant")
	}
	tr.answer(Identity{}, errors.New("synthetic outage"))
	siteAsk(t, m)
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("a failed /me granted from the earlier officer answer")
	}
	if s := m.Status(); !s.IsOfficer {
		t.Fatal("fixture: Status no longer keeps the last good answer, so this test no longer pins the trap")
	}
}

// A relink forgets the old link's officer answer before any new /me, and a
// member answer on the new link stays closed.
func TestSiteOfficerNowRelink(t *testing.T) {
	m, tr, _ := siteOfficerManager(t)
	tr.answer(siteOfficerID, nil)
	siteAsk(t, m)
	if !m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("fresh officer /me did not grant")
	}
	tr.relink()
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("old link's officer answer carried over a relink")
	}
	tr.answer(Identity{Role: "member"}, nil)
	siteAsk(t, m)
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("member on the new link granted")
	}
}

// An answer older than maxAge, an unlinked app or no answer at all never grants.
func TestSiteOfficerNowAgeAndLink(t *testing.T) {
	m, tr, now := siteOfficerManager(t)
	if m.SiteOfficerNow(time.Hour) {
		t.Fatal("granted with no /me answer")
	}
	tr.answer(siteOfficerID, nil)
	siteAsk(t, m)
	*now = now.Add(3 * time.Minute)
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("a /me older than maxAge granted")
	}
	if !m.SiteOfficerNow(10 * time.Minute) {
		t.Fatal("a /me within maxAge did not grant")
	}
	if m.SiteOfficerNow(0) {
		t.Fatal("zero maxAge granted")
	}
	tr.mu.Lock()
	tr.linked = false
	tr.mu.Unlock()
	if m.SiteOfficerNow(10 * time.Minute) {
		t.Fatal("unlinked app granted")
	}
}
