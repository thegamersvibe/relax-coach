package main

import (
	"context"
	"testing"
	"time"
)

// Real HTTP client: upload/start is paused (no signed storage PUT yet) while a
// newer /me answers with serverScoring missing. No raw bytes go out and the
// job is held, not removed.
func TestUploadOnlyHTTPUnknownBeforeFirstPUT(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlySite(f, "officer", true)
	f.holdPath = "/api/raid-logs/upload/start"
	if _, err := raidUploadOnlyCall(b, path); err != nil {
		t.Fatal(err)
	}
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no start request")
	}
	raidUploadOnlySite(f, "officer", omitSite)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := raidUploadOnlyCalls(f, "/storage/raw/")
	close(f.release)
	raidAutoWait(t, func() bool { return !m.Status().Busy })
	s := m.Status()
	after := raidUploadOnlyCalls(f, "/storage/raw/")
	if after != 0 || s.Pending != 1 {
		t.Fatalf("site on=%t; raw storage PUTs before/after unknown: %d/%d; pending=%d; %s", s.ServerScoring, before, after, s.Pending, s.Message)
	}
}
