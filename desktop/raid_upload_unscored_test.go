package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// A combat log that was never scored has no night file. The Settings upload
// action sends such a log through the Raids open route (raidOpen), the same
// scoring action as Raids -> Open path. Pin both halves of that route on one
// synthetic log: the saved-file bridge still refuses an empty night path and
// queues nothing, and raidOpen writes the night file and queues it.
func TestRaidUploadUnscoredLogQueuedByOpenRoute(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, _, dir := raidAutoUploads(t, b, true, true)
	raids := filepath.Join(filepath.Dir(configPath()), "raids")
	if names, _ := filepath.Glob(filepath.Join(raids, "*.json")); len(names) != 0 {
		t.Fatal("fixture log must start unscored", names)
	}
	request, _ := json.Marshal(map[string]string{"nightPath": "", "logPath": path})
	if _, err := b.Call("queueRaidUpload", nativeArgs(string(request))); err == nil || !strings.Contains(err.Error(), "Choose a saved raid night JSON file") {
		t.Fatal("saved-file action must not queue a log without its night file", err)
	}
	if m.Status().Pending != 0 {
		t.Fatal("saved-file action queued an unscored log")
	}
	raidCallHTML(t, b, "raidOpen", path)
	_, in := raidAutoQueued(t, dir)
	if in.Path != path || len(in.Nights) != 1 || !strings.HasPrefix(in.Nights[0].Name, "night-") {
		t.Fatalf("scoring must queue this log's raid night: %+v", in)
	}
	if _, err := os.Stat(filepath.Join(raids, in.Nights[0].Name)); err != nil {
		t.Fatal("queued night file was not written by scoring", err)
	}
}

// The Settings copy names the route for an unscored log, and the action's
// result has its own line, which the five-second status poll does not rewrite.
func TestNativeUploadUnscoredCopyRendered(t *testing.T) {
	html, err := renderNativeShell(View{}, true, "synthetic-bridge")
	if err != nil {
		t.Fatal(err)
	}
	// Scoring queues only eligible raid nights (queueSavedRaidPages skips the rest).
	for _, text := range []string{`id="raid-upload-result"`, "leave the night file empty", "scored on the Raids tab", "its eligible raid nights are queued"} {
		if !strings.Contains(html, text) {
			t.Error("missing", text)
		}
	}
}

// raidOpen renders a read or parse failure, and a log with no nights, as an
// error page rather than rejecting. Settings must tell that page from a scored
// one, so only an error page without a night carries data-raid-failed; a scored
// page keeps its save and upload notices without it. The UI test reads the
// rendered error page written here.
func TestNativeRaidUploadScoringErrorFixture(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	empty := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	failed := raidCallHTML(t, b, "raidOpen", empty)
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		if err := os.WriteFile(out+".raid-open-error", []byte(failed), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(failed, "no nights found in this combat log") || !strings.Contains(failed, `data-raid-failed="log"`) {
		t.Fatal("error page without a night has no log failure marker")
	}
	if missing := raidCallHTML(t, b, "raidOpen", filepath.Join(t.TempDir(), "missing.txt")); !strings.Contains(missing, `data-raid-failed="log"`) {
		t.Fatal("unreadable log has no failure marker")
	}
	path, _ := raidAutoLog(t, game)
	if scored := raidCallHTML(t, b, "raidOpen", path); strings.Contains(scored, "data-raid-failed") || !strings.Contains(scored, `id="raid-night-select"`) {
		t.Fatal("scored page carries the failure marker")
	}
	notice, err := renderRaidScreen(raidScreen{Page: &raidPageModel{}, Error: "Guild upload not queued: synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(notice, "data-raid-failed") || !strings.Contains(notice, "Guild upload not queued") {
		t.Fatal("a scored page's upload notice reads as a failed scoring")
	}
}

// Raid rules that fail to load also render a page without a night, but fixing
// or replacing the combat log cannot help there. The marker names the cause so
// Settings gives the right next step. The UI test reads the page written here.
func TestNativeRaidUploadConfigErrorFixture(t *testing.T) {
	_, a, old := raidOpeningFixture(t)
	old.Close()
	b := newNativeBridge(a, true, nativeServices{raidConfig: func() (cfg.Config, error) {
		return cfg.Config{}, errors.New("scoring.json: synthetic invalid rules")
	}})
	t.Cleanup(b.Close)
	page := raidCallHTML(t, b, "raidOpen", filepath.Join(t.TempDir(), "any.txt"))
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		if err := os.WriteFile(out+".raid-config-error", []byte(page), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(page, "Raid configuration: scoring.json: synthetic invalid rules") || !strings.Contains(page, `data-raid-failed="config"`) {
		t.Fatal("raid rules failure is not marked as a configuration error")
	}
}
