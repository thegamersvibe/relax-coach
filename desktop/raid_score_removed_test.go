package main

import (
	"encoding/json"
	"html"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The site answers off and the officer's queued upload-only job is removed:
// the local log stays, the status carries its path, and "Score on this PC"
// (scoreRemovedLog) runs the normal score-then-queue path (raidOpen with that
// path, which queues the log's eligible nights) once. Both builds.
func TestScoreRemovedLogRunsTheNormalScorePath(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	if s, err := raidUploadOnlyCall(b, path); err != nil || s.Pending != 1 {
		t.Fatalf("upload-only job not queued: %+v %v", s, err)
	}
	raidUploadOnlySite(f, "officer", false)
	m.Start()
	raidAutoWait(t, func() bool { s := b.uploadStatus(); return s.Pending == 0 && !s.Busy && s.RemovedLog != "" })
	s := b.uploadStatus()
	if s.PackMessage != upload.UploadOnlySiteOffRemoved || s.RemovedLog != path {
		t.Fatalf("status %+v, want the removed log %q", s.Status, path)
	}
	if kept, err := os.ReadFile(path); err != nil || string(kept) != string(raw) {
		t.Fatal("local combat log changed", err)
	}
	if raidUploadOnlyCalls(f, "/api/raid-logs") != 0 || raidUploadOnlyJobs(t, dir) != 0 {
		t.Fatal("the removed upload-only job was sent or kept")
	}
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out+".upload-only-site-off-removed.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	v, err := b.Call("scoreRemovedLog", nil)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := v.(string)
	if !strings.Contains(page, `data-raid-original-path="`+html.EscapeString(path)+`"`) || strings.Contains(page, "data-raid-failed") {
		t.Fatal("Score on this PC did not open the removed log on the Raids page")
	}
	if s := b.uploadStatus(); s.RemovedLog != "" {
		t.Fatalf("the button stays after use: %+v", s.Status)
	}
	// Scoring queued the log's raid night with its night file: the scored job
	// goes out (raw upload) or is still queued.
	raidAutoWait(t, func() bool { return raidUploadOnlyCalls(f, "/api/raid-logs") > 0 || raidUploadOnlyJobs(t, dir) > 0 })
	if _, err := b.Call("scoreRemovedLog", nil); err == nil {
		t.Fatal("a second click scored again")
	}
	if kept, err := os.ReadFile(path); err != nil || string(kept) != string(raw) {
		t.Fatal("local combat log changed", err)
	}
}
