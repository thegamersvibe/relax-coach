package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Upload log is every linked guild member's while the site scores uploaded
// logs: a member's Upload log queues the raw log alone and the worker sends
// it, ending on the upload-only line (any build, with the switch override).
func TestUploadOnlyMemberSendsRawAlone(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "member")
	s, err := raidUploadOnlyCall(b, path)
	if err != nil || !s.ServerScoring || s.Pending != 1 || raidUploadOnlyJobs(t, dir) != 1 {
		t.Fatalf("member upload-only not queued: status %+v err %v", s, err)
	}
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	if msg := m.Status().Message; msg != upload.UploadOnlyDone {
		t.Fatalf("finished on %q", msg)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete[raidUploadHash(raw)] || len(f.nights) != 0 {
		t.Fatalf("raw complete=%v nights=%d", f.complete[raidUploadHash(raw)], len(f.nights))
	}
}

// The flag-on build end to end with no override: a member's Upload log runs
// once the site's /me says on, and is refused with the short reason while the
// switch is off, missing or malformed (nothing queued, nothing sent).
func TestUploadOnlyMemberLiveBuild(t *testing.T) {
	if !upload.ServerScoringLive {
		t.Skip("default build: server scoring is off; CI runs this with -tags serverscoringlive")
	}
	for name, site := range map[string]any{"off": false, "missing": omitSite, "null": nil} {
		game, _, b := raidOpeningFixture(t)
		path, _ := raidAutoLog(t, game)
		_, f, dir := raidAutoUploads(t, b, true, true)
		raidUploadOnlySite(f, "member", site)
		if _, err := raidUploadOnlyCall(b, path); err == nil || err.Error() != upload.UploadOnlySiteOff {
			t.Fatalf("%s: member upload-only with the switch not on: %v", name, err)
		}
		if raidUploadOnlyJobs(t, dir) != 0 || raidUploadOnlyCalls(f, "/api/raid-logs") != 0 {
			t.Fatalf("%s: a refused member upload started", name)
		}
	}
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	raidUploadOnlyRole(f, "member")
	if _, err := raidUploadOnlyCall(b, path); err != nil || raidUploadOnlyJobs(t, dir) != 1 {
		t.Fatalf("member upload-only not queued: %v", err)
	}
	if s := b.uploadStatus(); !s.ServerScoring || s.UploadOnlyNote != "" {
		t.Fatal("the flag-on build does not offer a member upload-only with the site on")
	}
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	if msg := m.Status().Message; msg != upload.UploadOnlyDone || strings.Contains(msg, "officer") {
		t.Fatalf("finished on %q", msg)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete[raidUploadHash(raw)] || len(f.nights) != 0 {
		t.Fatalf("raw complete=%v nights=%d", f.complete[raidUploadHash(raw)], len(f.nights))
	}
}
