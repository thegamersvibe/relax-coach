package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The flag-on build (-tags serverscoringlive), end to end through the real
// client and the HTTP fixture, with no SetServerScoring override: once the
// site's /me says server scoring is on, an officer's Upload log sends the raw log alone, and a device whose role leaves the member set before the worker
// sends uploads nothing (#163 a) and keeps the refusal notice.
func TestUploadOnlyLiveBuildEndToEnd(t *testing.T) {
	if !upload.ServerScoringLive {
		t.Skip("default build: server scoring is off; CI runs this with -tags serverscoringlive")
	}
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	raidUploadOnlyRole(f, "officer")
	if s := b.uploadStatus(); s.ServerScoring || s.UploadOnlyNote != upload.UploadOnlySiteOff {
		t.Fatal("the flag-on build offers upload-only before the site answered")
	}
	if _, err := raidUploadOnlyCall(b, path); err != nil || raidUploadOnlyJobs(t, dir) != 1 {
		t.Fatalf("officer upload-only not queued: %v", err)
	}
	if s := b.uploadStatus(); !s.ServerScoring || s.UploadOnlyNote != "" {
		t.Fatal("the flag-on build does not offer upload-only with the site on")
	}
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	if msg := m.Status().Message; msg != upload.UploadOnlyDone {
		t.Fatalf("finished on %q", msg)
	}
	f.mu.Lock()
	complete, nights := f.complete[raidUploadHash(raw)], len(f.nights)
	f.mu.Unlock()
	if !complete || nights != 0 {
		t.Fatalf("raw complete=%v nights=%d", complete, nights)
	}
}

func TestUploadOnlyLiveBuildDemotedBeforeSend(t *testing.T) {
	if !upload.ServerScoringLive {
		t.Skip("default build: server scoring is off; CI runs this with -tags serverscoringlive")
	}
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	raidUploadOnlyRole(f, "officer")
	if _, err := raidUploadOnlyCall(b, path); err != nil || raidUploadOnlyJobs(t, dir) != 1 {
		t.Fatalf("officer upload-only not queued: %v", err)
	}
	raidUploadOnlyRole(f, "raider")
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy && m.Status().Role == "raider" })
	if n := raidUploadOnlyCalls(f, "/api/raid-logs/upload"); n != 0 {
		t.Fatalf("a demoted device sent its upload-only job (%d raw calls)", n)
	}
	s := b.uploadStatus()
	if s.Message != upload.UploadOnlyMembersOnly || s.PackMessage != upload.UploadOnlyMembersOnly || strings.Contains(s.Message, "uploaded") {
		t.Fatalf("refusal not reported: %q / %q", s.Message, s.PackMessage)
	}
}
