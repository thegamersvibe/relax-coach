package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// A queue a build with server scoring on wrote, reopened by this release (a
// downgrade), drops the upload-only job and says so. The notice must reach
// the Settings upload area, not only the Raids page, which an account without
// a local Raids view never renders. The status written here is the one the UI
// test shows with HasRaids false and true.
func TestUploadOnlyRemovedNoticeReachesSettings(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	if s, err := raidUploadOnlyCall(b, path); err != nil || s.Pending != 1 {
		t.Fatalf("upload-only job not queued: %+v %v", s, err)
	}
	m.Close()
	again, _, err := newGuildUploads(f.server.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	b.services.uploads = again
	v, err := b.Call("guildUploadStatus", nil)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := v.(nativeUploadStatus)
	if upload.ServerScoringLive {
		// The flag-on build reopens its own queue: no downgrade, the job stays.
		if s.Pending != 1 || s.PackMessage != "" || raidUploadOnlyJobs(t, dir) != 1 {
			t.Fatalf("flag-on build dropped its own upload-only job: %+v", s)
		}
		return
	}
	if s.Pending != 0 || s.PackMessage != upload.UploadOnlyRemoved || raidUploadOnlyJobs(t, dir) != 0 {
		t.Fatalf("release build kept the upload-only job or lost its notice: %+v", s)
	}
	// The status carries the removed job's log for "Score on this PC".
	if s.RemovedLog != path {
		t.Fatalf("removed log %q, want %q", s.RemovedLog, path)
	}
	if kept, err := os.ReadFile(path); err != nil || string(kept) != string(raw) {
		t.Fatal("local combat log changed", err)
	}
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out+".upload-only-removed.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	html, err := renderNativeShell(View{}, true, "synthetic-bridge")
	if err != nil {
		t.Fatal(err)
	}
	settings := html[strings.Index(html, `id="settings-view"`):]
	if strings.Contains(html, `id="raid-pack-status"`) || !strings.Contains(settings, `id="raid-upload-pack-status"`) {
		t.Fatal("without the Raids view the removal notice has no Settings line")
	}
}
