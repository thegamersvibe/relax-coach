package upload

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// meAnswer decodes a /me body as the real client does.
func meAnswer(t *testing.T, body string) Identity {
	t.Helper()
	var v Identity
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *siteTransport) answer(v Identity) {
	f.siteMu.Lock()
	defer f.siteMu.Unlock()
	f.identity, f.meErr = v, nil
}

// /me's serverScoring has three states: the literal true is on, the literal
// false is off, and anything else (missing, null, another type) is unknown.
// The role is read in every case.
func TestIdentityServerScoringThreeStates(t *testing.T) {
	type want struct{ on, off bool }
	for body, w := range map[string]want{
		`{"role":"officer","isOfficer":true,"serverScoring":true}`:    {true, false},
		`{"role":"officer","isOfficer":true,"serverScoring":false}`:   {false, true},
		`{"role":"officer","isOfficer":true,"serverScoring": false }`: {false, true},
		`{"role":"officer","isOfficer":true}`:                         {false, false},
		`{"role":"officer","isOfficer":true,"serverScoring":null}`:    {false, false},
		`{"role":"officer","isOfficer":true,"serverScoring":"false"}`: {false, false},
		`{"role":"officer","isOfficer":true,"serverScoring":0}`:       {false, false},
		`{"role":"officer","isOfficer":true,"serverScoring":{}}`:      {false, false},
		`{"role":"officer","isOfficer":true,"serverScoring":[]}`:      {false, false},
	} {
		v := meAnswer(t, body)
		if v.ServerScoring != w.on || v.ServerScoringOff != w.off || v.Role != "officer" || !v.IsOfficer {
			t.Errorf("%s: %+v, want on=%v off=%v", body, v, w.on, w.off)
		}
	}
}

// The site answers /me but cannot say whether it scores (null, missing or
// another type: a failed or slow switch read, or a site without the field).
// That is not "off": the queued upload-only job is held (not sent, not
// removed), nothing is noticed as removed, and Settings still gives the
// off-until reason.
func TestUploadOnlySiteUnknownHoldsQueuedJob(t *testing.T) {
	for name, body := range map[string]string{
		"null":    `{"role":"officer","isOfficer":true,"serverScoring":null}`,
		"missing": `{"role":"officer","isOfficer":true}`,
		"string":  `{"role":"officer","isOfficer":true,"serverScoring":"false"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newSiteTransport(true)
			m, dir := queueOnSite(t, f)
			defer m.Close()
			f.answer(meAnswer(t, body))
			f.calls = nil
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return strings.Contains(f.seen(), "me") && !s.Busy })
			if calls := f.seen(); strings.Contains(calls, "raw") || strings.Contains(calls, "night") {
				t.Fatalf("sent with the site's switch unknown: %s", calls)
			}
			if s.Pending != 1 || len(queuedJobs(t, dir).Jobs) != 1 || s.PackMessage != "" || s.RemovedLog != "" {
				t.Fatalf("an unknown answer removed the job: %+v", s)
			}
			if s.ServerScoring || s.UploadOnlyNote != UploadOnlySiteOff {
				t.Fatalf("Settings note %+v", s)
			}
		})
	}
}

// Only the literal false removes the queued upload-only job.
func TestUploadOnlySiteFalseRemovesQueuedJob(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	defer m.Close()
	f.answer(meAnswer(t, `{"role":"officer","isOfficer":true,"serverScoring":false}`))
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.PackMessage == UploadOnlySiteOffRemoved })
	if strings.Contains(f.seen(), "raw") || len(queuedJobs(t, dir).Jobs) != 0 || s.RemovedLog == "" {
		t.Fatalf("calls %s status %+v", f.seen(), s)
	}
}

// An unknown answer while a job is held sets a bounded, doubling retry: /me
// is asked again later (that branch set no timer, so the job waited for an
// unrelated wake) but never in a loop.
func TestUploadOnlySiteUnknownBacksOff(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	m.retryBase = 20 * time.Millisecond
	f.answer(meAnswer(t, `{"role":"officer","isOfficer":true,"serverScoring":null}`))
	f.calls = nil
	n := meCallsFor(m, f.seen, 500*time.Millisecond)
	if n < 2 {
		t.Fatalf("/me asked %d times in 500ms with a held job: no retry was set", n)
	}
	if n > 8 {
		t.Fatalf("/me asked %d times in 500ms with a held job: hot loop", n)
	}
	if s := m.Status(); s.Pending != 1 || strings.Contains(f.seen(), "raw") {
		t.Fatalf("calls %s status %+v", f.seen(), s)
	}
}
