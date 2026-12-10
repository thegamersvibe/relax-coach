package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	for _, text := range []string{`id="raid-upload-result"`, "leave the night file empty", "scored on the Raids tab"} {
		if !strings.Contains(html, text) {
			t.Error("missing", text)
		}
	}
}
