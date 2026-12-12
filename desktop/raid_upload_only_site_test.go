package main

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidUploadOnlySite makes the fixture site answer /me with role and, unless
// site is omitSite, serverScoring: site.
var omitSite = new(int)

func raidUploadOnlySite(f *raidUploadServer, role string, site any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extension = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.URL.Path != "/api/companion/me" {
			return false
		}
		body := map[string]any{"role": role, "isOfficer": role == "officer" || role == "admin"}
		if site != omitSite {
			body["serverScoring"] = site
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
		return true
	}
}

// The tag-on build (what 1.9.8 ships): an officer's Upload log runs only when
// the site's /me says serverScoring true; off, missing or malformed refuses with
// the short reason, queues nothing and sends no raw log.
func TestUploadOnlySiteSwitchLiveBuild(t *testing.T) {
	if !upload.ServerScoringLive {
		t.Skip("default build: server scoring is off; CI runs this with -tags serverscoringlive")
	}
	for name, site := range map[string]any{"off": false, "missing": omitSite, "string": "true", "null": nil} {
		game, _, b := raidOpeningFixture(t)
		path, _ := raidAutoLog(t, game)
		_, f, dir := raidAutoUploads(t, b, true, true)
		raidUploadOnlySite(f, "officer", site)
		if _, err := raidUploadOnlyCall(b, path); err == nil || err.Error() != upload.UploadOnlySiteOff {
			t.Fatalf("%s: upload-only ran: %v", name, err)
		}
		if raidUploadOnlyJobs(t, dir) != 0 || raidUploadOnlyCalls(f, "/api/raid-logs/upload") != 0 {
			t.Fatalf("%s: refused upload-only touched the queue or sent a raw log", name)
		}
		if s := b.uploadStatus(); s.ServerScoring || s.UploadOnlyNote != upload.UploadOnlySiteOff {
			t.Fatalf("%s: status %+v", name, s.Status)
		}
	}
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	_, f, dir := raidAutoUploads(t, b, true, true)
	raidUploadOnlySite(f, "officer", true)
	if _, err := raidUploadOnlyCall(b, path); err != nil || raidUploadOnlyJobs(t, dir) != 1 {
		t.Fatalf("site on: upload-only not queued: %v", err)
	}
	if s := b.uploadStatus(); !s.ServerScoring || s.UploadOnlyNote != "" {
		t.Fatalf("site on: status %+v", s.Status)
	}
}

// The default build is unchanged: the site's switch is never asked for and
// never offers upload-only; Settings shows no upload-only reason.
func TestUploadOnlySiteSwitchDefaultBuild(t *testing.T) {
	if upload.ServerScoringLive {
		t.Skip("flag-on build (-tags serverscoringlive)")
	}
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	_, f, dir := raidAutoUploads(t, b, true, true)
	raidUploadOnlySite(f, "officer", true)
	if _, err := raidUploadOnlyCall(b, path); err == nil || err.Error() != raidUploadOnlyUnavailable {
		t.Fatalf("upload-only ran in the default build: %v", err)
	}
	if raidUploadOnlyCalls(f, "/") != 0 || raidUploadOnlyJobs(t, dir) != 0 {
		t.Fatal("refused upload-only touched the site or the queue")
	}
	if s := b.uploadStatus(); s.ServerScoring || s.UploadOnlyNote != "" {
		t.Fatalf("status %+v", s.Status)
	}
}

// Both builds: with the app's switch on (as 1.9.8 ships) and the site saying
// off, Settings gets the short reason; Go writes that status for the offline
// UI tests.
func TestUploadOnlySiteOffStatusFixture(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlySite(f, "officer", false)
	if _, err := raidUploadOnlyCall(b, path); err == nil || err.Error() != upload.UploadOnlySiteOff || raidUploadOnlyJobs(t, dir) != 0 {
		t.Fatalf("site off: %v", err)
	}
	s := b.uploadStatus()
	if s.ServerScoring || s.UploadOnlyNote != upload.UploadOnlySiteOff || !s.IsOfficer || s.Role != "officer" {
		t.Fatalf("status %+v", s.Status)
	}
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out+".upload-only-site-off.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
