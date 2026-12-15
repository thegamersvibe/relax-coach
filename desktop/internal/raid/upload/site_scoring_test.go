package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// siteTransport answers /me with an identity and the site's server-scoring
// switch the test can change while the manager runs.
type siteTransport struct {
	*testTransport
	siteMu   sync.Mutex
	identity Identity
	meErr    error
}

func (f *siteTransport) Me(context.Context) (Identity, error) {
	f.add("me")
	f.siteMu.Lock()
	defer f.siteMu.Unlock()
	return f.identity, f.meErr
}
func (f *siteTransport) set(on bool, err error) {
	f.siteMu.Lock()
	defer f.siteMu.Unlock()
	f.identity = Identity{Role: "officer", IsOfficer: true, ServerScoring: on, ServerScoringOff: !on} // an explicit answer
	f.meErr = err
}

// siteAnswered gives a manager this session's /me answer, as the app's Upload
// log action does before it queues.
func siteAnswered(t *testing.T, m *Manager) {
	t.Helper()
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func newSiteTransport(on bool) *siteTransport {
	f := &siteTransport{testTransport: &testTransport{linked: true}}
	f.set(on, nil)
	return f
}

// /me's serverScoring is read strictly: only the JSON literal true turns it on;
// missing, null, a string, a number or an object reads off, and the role is
// still read.
func TestIdentityServerScoringStrict(t *testing.T) {
	for body, want := range map[string]bool{
		`{"role":"officer","isOfficer":true,"serverScoring":true}`:     true,
		`{"role":"officer","isOfficer":true,"serverScoring": true }`:   true,
		`{"role":"officer","isOfficer":true,"serverScoring":false}`:    false,
		`{"role":"officer","isOfficer":true}`:                          false,
		`{"role":"officer","isOfficer":true,"serverScoring":null}`:     false,
		`{"role":"officer","isOfficer":true,"serverScoring":"true"}`:   false,
		`{"role":"officer","isOfficer":true,"serverScoring":1}`:        false,
		`{"role":"officer","isOfficer":true,"serverScoring":{"on":1}}`: false,
		`{"role":"officer","isOfficer":true,"serverScoring":[true]}`:   false,
	} {
		var v Identity
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if v.ServerScoring != want || v.Role != "officer" || !v.IsOfficer {
			t.Errorf("%s: got %+v want serverScoring=%v", body, v, want)
		}
	}
	// The switch is not part of the identity the night-permission file keeps.
	b, _ := json.Marshal(Identity{Role: "officer", IsOfficer: true, ServerScoring: true})
	if strings.Contains(string(b), "erverScoring") {
		t.Fatalf("identity marshals the site switch: %s", b)
	}
}

// Upload-only is offered only after this session's /me said the site's
// server_scoring_publish switch is on: unknown (no answer yet), off and a
// failed /me are not offered, and Settings gets the short reason.
func TestUploadOnlyOfferedOnlyWhenSiteSaysOn(t *testing.T) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	_, found := foundInput(t, []byte("synthetic\n"))
	if s := m.Status(); s.ServerScoring || s.UploadOnlyNote != UploadOnlySiteOff {
		t.Fatalf("offered before the site answered: %+v", s)
	}
	if err := m.Enqueue(found); err == nil || err.Error() != UploadOnlyOff {
		t.Fatalf("enqueued before the site answered: %v", err)
	}
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("officer check: %v %v", ok, err)
	}
	if s := m.Status(); !s.ServerScoring || s.UploadOnlyNote != "" || !m.ServerScoring() {
		t.Fatalf("site on is not offered: %+v", s)
	}

	for name, set := range map[string]func(){
		"off":   func() { f.set(false, nil) },
		"error": func() { f.set(true, errors.New("offline")) },
	} {
		f.set(true, nil)
		_, _ = m.Officer(context.Background())
		if !m.ServerScoring() {
			t.Fatalf("%s: control: not on", name)
		}
		set()
		_, _ = m.Officer(context.Background())
		if s := m.Status(); s.ServerScoring || s.UploadOnlyNote != UploadOnlySiteOff || m.ServerScoring() {
			t.Fatalf("%s: still offered: %+v", name, s)
		}
		if err := m.Enqueue(found); err == nil || err.Error() != UploadOnlyOff {
			t.Fatalf("%s: enqueued: %v", name, err)
		}
	}
}

// The site's answer never turns on upload-only in a build with the switch off,
// and that build's Settings shows no upload-only reason (unchanged UI).
func TestBuildOffIgnoresSiteSwitch(t *testing.T) {
	f := newSiteTransport(true)
	m, err := newManager(t.TempDir(), f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	_, _ = m.Officer(context.Background())
	if s := m.Status(); s.ServerScoring || s.UploadOnlyNote != "" || m.ServerScoring() {
		t.Fatalf("build off offers upload-only: %+v", s)
	}
}

// NewManager (the shipped switch): the tag-on build offers upload-only only
// after the site says on; the default build never does.
func TestShippedBuildFollowsSite(t *testing.T) {
	f := newSiteTransport(true)
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.ServerScoring() {
		t.Fatal("offered before the site answered")
	}
	_, _ = m.Officer(context.Background())
	if m.ServerScoring() != ServerScoringLive {
		t.Fatalf("site on: offered=%v build=%v", m.ServerScoring(), ServerScoringLive)
	}
	f.set(false, nil)
	_, _ = m.Officer(context.Background())
	if m.ServerScoring() {
		t.Fatal("site off still offered")
	}
}

func queueOnSite(t *testing.T, f *siteTransport) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, found := foundInput(t, []byte("synthetic\n"))
	if err := m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	return m, dir
}

// The switch flips off after an upload-only job was queued: the worker's fresh
// /me says off, so nothing is sent; the job is removed with a notice that stays
// (as a build with the switch off removes one, #157), the local log is kept,
// and a scored job beside it still uploads.
func TestUploadOnlySiteOffDropsQueuedJob(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	defer m.Close()
	scored := rawInput(t, []byte("other synthetic\n"))
	if err := m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	f.set(false, nil)
	f.reset()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && strings.Contains(s.Message, "uploaded") })
	if calls := f.seen(); strings.Count(calls, "raw") != 1 || !strings.Contains(calls, "night") {
		t.Fatalf("calls %s: only the scored job may upload", calls)
	}
	if s.PackMessage != UploadOnlySiteOffRemoved || s.ServerScoring {
		t.Fatalf("status %+v", s)
	}
	if st := queuedJobs(t, dir); len(st.Jobs) != 0 || st.PackNotice != UploadOnlySiteOffRemoved {
		t.Fatalf("removal not saved: %+v", st)
	}
}

// The only job is upload-only and the switch flips off: it is removed before
// anything is sent and the status says why.
func TestUploadOnlySiteOffSendsNothing(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	defer m.Close()
	in := queuedJobs(t, dir).Jobs[0].Input
	f.set(false, nil)
	f.reset()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Message != "" })
	if calls := f.seen(); strings.Contains(calls, "raw") || strings.Contains(calls, "night") {
		t.Fatalf("an upload-only job was sent with the site off: %s", calls)
	}
	if s.Message != UploadOnlySiteOffRemoved || s.PackMessage != UploadOnlySiteOffRemoved || s.Message == UploadOnlyDone {
		t.Fatalf("status %+v", s)
	}
	if _, err := os.Stat(in.Path); err != nil {
		t.Fatalf("local log not kept: %v", err)
	}
}

// A failed /me is not an answer: the queued upload-only job is held (not sent,
// not removed) and goes out once the site answers on.
func TestUploadOnlySiteErrorHoldsQueuedJob(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	defer m.Close()
	// The held job's backoff asks /me again (ordinary wakes wait for it, #184).
	m.retryBase = 20 * time.Millisecond
	f.set(true, errors.New("offline"))
	f.reset()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") && s.Message == "offline" })
	if calls := f.seen(); strings.Contains(calls, "raw") {
		t.Fatalf("sent while the site did not answer: %s", calls)
	}
	if st := queuedJobs(t, dir); len(st.Jobs) != 1 || st.PackNotice != "" {
		t.Fatalf("held job changed: %+v", st)
	}
	if m.ServerScoring() {
		t.Fatal("a failed /me kept upload-only offered")
	}
	f.set(true, nil)
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Message == UploadOnlyDone })
	if calls := f.seen(); strings.Count(calls, "raw") != 1 || !s.ServerScoring {
		t.Fatalf("held job not sent once the site answered on: %s %+v", calls, s)
	}
}

// A restart forgets the site's answer: a queued upload-only job is kept at load
// and waits for this session's /me; it goes out when that says on.
func TestUploadOnlyRestartWaitsForSite(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	m.Close()
	again, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.ServerScoring() || len(queuedJobs(t, dir).Jobs) != 1 {
		t.Fatal("a cached 'on' from an earlier session was used, or the job was dropped at load")
	}
	f.reset()
	again.Start()
	waitStatus(t, again, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Message == UploadOnlyDone })
	if calls := f.seen(); !strings.HasPrefix(calls, "me") || strings.Count(calls, "raw") != 1 {
		t.Fatalf("calls %s", calls)
	}
}
