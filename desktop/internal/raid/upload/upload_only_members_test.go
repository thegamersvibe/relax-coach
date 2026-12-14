package upload

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

// Upload-only is every linked guild member's while the site's /me says it
// scores uploaded logs (server_scoring_publish on). The switch stays the
// fallback: off, unknown or a failed /me leaves the app scoring as today, for
// members and officers alike. Each test runs in both builds: the manager is
// built with the switch-on override, as the release build ships.

func memberAnswer(role string, site siteSwitch) Identity {
	return Identity{Role: role, IsOfficer: role == "officer" || role == "admin", ServerScoring: site == siteOn, ServerScoringOff: site == siteOff}
}

func memberManager(t *testing.T, f *siteTransport, build bool) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := newManager(dir, f, build)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, dir
}

// Member (and officer, admin) + switch on: Upload log is offered, the job is
// queued and the worker sends the raw log alone, ending on the upload-only line.
func TestUploadOnlyEveryMemberSiteOnSends(t *testing.T) {
	for _, role := range []string{"member", "officer", "admin"} {
		t.Run(role, func(t *testing.T) {
			f := newSiteTransport(true)
			f.answer(memberAnswer(role, siteOn))
			m, dir := memberManager(t, f, true)
			if _, err := m.Officer(context.Background()); err != nil {
				t.Fatal(err)
			}
			if s := m.Status(); !s.ServerScoring || s.UploadOnlyNote != "" {
				t.Fatalf("%s: upload-only not offered with the site on: %+v", role, s)
			}
			_, found := foundInput(t, []byte("synthetic member upload-only\n"))
			if err := m.Enqueue(found); err != nil {
				t.Fatalf("%s: upload-only refused at enqueue: %v", role, err)
			}
			f.reset()
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
			calls := f.seen()
			if !strings.Contains(calls, "raw") || strings.Contains(calls, "night") {
				t.Fatalf("%s: upload-only did not send the raw log alone: %s (%+v)", role, calls, s)
			}
			if s.Message != UploadOnlyDone || s.PackMessage != "" {
				t.Fatalf("%s: finished on %q, notice %q", role, s.Message, s.PackMessage)
			}
			if st := queuedJobs(t, dir); len(st.Jobs) != 0 || st.PackNotice != "" {
				t.Fatalf("%s: queue after the send: %+v", role, st)
			}
		})
	}
}

// Member + switch off: not offered (Settings' short reason, Enqueue refuses),
// a queued upload-only job is removed with the off notice, and a scored
// upload goes out as today (night file and raw log).
func TestUploadOnlyMemberSiteOffUnchanged(t *testing.T) {
	f := newSiteTransport(true)
	f.answer(memberAnswer("member", siteOn))
	m, dir := memberManager(t, f, true)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, found := foundInput(t, []byte("synthetic member off\n"))
	if err := m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	f.answer(memberAnswer("member", siteOff))
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && strings.Contains(f.seen(), "me") })
	if strings.Contains(f.seen(), "raw") || s.Message != UploadOnlySiteOffRemoved || s.PackMessage != UploadOnlySiteOffRemoved {
		t.Fatalf("switch off: calls %s, status %+v", f.seen(), s)
	}
	if st := queuedJobs(t, dir); len(st.Jobs) != 0 || st.PackNotice != UploadOnlySiteOffRemoved {
		t.Fatalf("switch off: queue %+v", st)
	}
	if s := m.Status(); s.ServerScoring || s.UploadOnlyNote != UploadOnlySiteOff {
		t.Fatalf("switch off still offers upload-only: %+v", s)
	}
	_, other := foundInput(t, []byte("synthetic member off again\n"))
	if err := m.Enqueue(other); err == nil || err.Error() != UploadOnlyOff {
		t.Fatalf("switch off: enqueue %v", err)
	}
	f.reset()
	if err := m.Enqueue(rawInput(t, []byte("synthetic member scored\n"))); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	s = waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && strings.Contains(s.Message, "uploaded") })
	if calls := f.seen(); !strings.Contains(calls, "night") || !strings.Contains(calls, "raw") || s.Message == UploadOnlyDone {
		t.Fatalf("switch off: scored upload changed: %s (%q)", calls, s.Message)
	}
}

// Member + switch unknown (serverScoring missing) or a failed /me: the queued
// upload-only job is held (kept, not sent), as for an officer today.
func TestUploadOnlyMemberSiteUnknownHolds(t *testing.T) {
	for _, kind := range []string{"missing", "failed"} {
		t.Run(kind, func(t *testing.T) {
			f := newSiteTransport(true)
			f.answer(memberAnswer("member", siteOn))
			m, dir := memberManager(t, f, true)
			if _, err := m.Officer(context.Background()); err != nil {
				t.Fatal(err)
			}
			_, found := foundInput(t, []byte("synthetic member unknown\n"))
			if err := m.Enqueue(found); err != nil {
				t.Fatal(err)
			}
			if kind == "missing" {
				f.answer(memberAnswer("member", siteUnknown))
			} else {
				f.siteMu.Lock()
				f.meErr = errors.New("synthetic offline")
				f.siteMu.Unlock()
			}
			f.reset()
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") })
			if strings.Contains(f.seen(), "raw") || s.Pending != 1 {
				t.Fatalf("%s: held job sent or dropped: calls %s, status %+v", kind, f.seen(), s)
			}
			if kind == "missing" && s.Message != UploadOnlySiteHeld {
				t.Fatalf("%s: line %q", kind, s.Message)
			}
			if st := queuedJobs(t, dir); len(st.Jobs) != 1 || st.PackNotice != "" {
				t.Fatalf("%s: queue %+v", kind, st)
			}
			if s.ServerScoring || s.UploadOnlyNote != UploadOnlySiteOff {
				t.Fatalf("%s: upload-only offered while unknown: %+v", kind, s)
			}
		})
	}
}

// The default build (switch off): a member with the site on is offered no
// upload-only, and Enqueue refuses one.
func TestUploadOnlyMemberDefaultBuildUnchanged(t *testing.T) {
	f := newSiteTransport(true)
	f.answer(memberAnswer("member", siteOn))
	m, _ := memberManager(t, f, false)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(); s.ServerScoring || s.UploadOnlyNote != "" {
		t.Fatalf("default build offers upload-only: %+v", s)
	}
	_, found := foundInput(t, []byte("synthetic member default build\n"))
	if err := m.Enqueue(found); err == nil || err.Error() != UploadOnlyOff {
		t.Fatalf("default build: enqueue %v", err)
	}
}

// memberRelinkTransport is a siteTransport with a device link generation.
type memberRelinkTransport struct {
	*siteTransport
	gen atomic.Uint64
}

func (x *memberRelinkTransport) linkGeneration() uint64 { return x.gen.Load() }

// A relink forgets the old link's answer (role and switch): upload-only is no
// longer offered until the new link's /me answers, and a queued job goes out
// only after the new link's member answer says the site is on.
func TestUploadOnlyMemberRelinkResets(t *testing.T) {
	x := &memberRelinkTransport{siteTransport: newSiteTransport(true)}
	x.answer(memberAnswer("member", siteOn))
	dir := t.TempDir()
	m, err := newManager(dir, x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, found := foundInput(t, []byte("synthetic member relink\n"))
	if err := m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	x.gen.Add(1)
	if m.ServerScoring() {
		t.Fatal("the old link's answer still offers upload-only")
	}
	if s := m.Status(); s.Role != "" || s.IsOfficer || s.ServerScoring {
		t.Fatalf("relink kept the old link's answer: %+v", s)
	}
	_, other := foundInput(t, []byte("synthetic member relink other\n"))
	if err := m.Enqueue(other); err == nil || err.Error() != UploadOnlyOff {
		t.Fatalf("relink: enqueue before a new answer: %v", err)
	}
	x.reset()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Role == "member" })
	if calls := x.seen(); !strings.Contains(calls, "me") || !strings.Contains(calls, "raw") || s.Message != UploadOnlyDone {
		t.Fatalf("relink: the new link's member answer did not send: %s (%+v)", calls, s)
	}
}

// A role outside the site's member set (fail closed) is refused at send time,
// as a demotion was before: removed with the refusal notice, nothing sent.
func TestUploadOnlyNonMemberRoleRefused(t *testing.T) {
	f := newSiteTransport(true)
	f.answer(memberAnswer("member", siteOn))
	m, dir := memberManager(t, f, true)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, found := foundInput(t, []byte("synthetic non-member\n"))
	if err := m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	f.answer(memberAnswer("raider", siteOn))
	f.reset()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Role == "raider" })
	if strings.Contains(f.seen(), "raw") || s.Message != UploadOnlyOfficersOnly {
		t.Fatalf("non-member role: calls %s, status %+v", f.seen(), s)
	}
	if st := queuedJobs(t, dir); len(st.Jobs) != 0 || st.PackNotice != UploadOnlyOfficersOnly {
		t.Fatalf("non-member role: queue %+v", st)
	}
}
