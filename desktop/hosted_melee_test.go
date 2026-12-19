package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// W3 melee cells (D1 = b): fetched from their own route into their own cache,
// only once the app reads them (score.MeleeCellsReady). Until then the app
// asks for nothing new: start-up requests are exactly what 1.9.12 sends.
// The answer tests take a minute's budget so they wait for the answer rather
// than race a short deadline on a loaded machine.

func meleeFixtureBytes(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("raidrules", "testdata", "melee-snapshot-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHostedMeleeGateClosedMakesNoRequest(t *testing.T) {
	if score.MeleeCellsReady {
		t.Skip("gate open: covered by TestHostedMeleeValidDownloadIsCachedThenConditional")
	}
	site := newHostedSite(t, serveSnapshot(meleeFixtureBytes(t), hostedTag(meleeFixtureBytes(t))))
	c := hostedClient(t, site.URL, true)
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	refreshHostedMelee(context.Background(), score.MeleeCellsReady, c, dir, hostedTestBudget)
	if site.hits.Load() != 0 {
		t.Fatalf("gate closed: %d requests", site.hits.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, "baseline-melee.json")); err == nil {
		t.Fatal("gate closed: a melee cache was written")
	}
}

func TestHostedMeleeValidDownloadIsCachedThenConditional(t *testing.T) {
	logs := captureLog(t)
	b := meleeFixtureBytes(t)
	var paths []string
	site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		serveSnapshot(b, hostedTag(b))(w, r)
	})
	c := hostedClient(t, site.URL, true)
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	refreshHostedMelee(context.Background(), true, c, dir, time.Minute)
	got, err := os.ReadFile(filepath.Join(dir, "baseline-melee.json"))
	if err != nil || !bytes.Equal(got, b) || raidrules.HostedMeleeETag(dir) != hostedTag(b) {
		t.Fatalf("valid download not cached: %v", err)
	}
	refreshHostedMelee(context.Background(), true, c, dir, time.Minute)
	matches, _ := site.seen()
	if site.hits.Load() != 2 || matches[0] != "" || matches[1] != hostedTag(b) {
		t.Fatalf("requests %d, If-None-Match %q", site.hits.Load(), matches)
	}
	if paths[0] != "/api/companion/baseline-melee" {
		t.Fatalf("route %q", paths[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "baseline-forever.json")); err == nil {
		t.Fatal("the melee refresh wrote the snapshot cache")
	}
	assertNoSecrets(t, site.URL, logs.String())
}

func TestHostedMeleeRefusedDownloadKeepsTheCache(t *testing.T) {
	logs := captureLog(t)
	b := meleeFixtureBytes(t)
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	if _, err := raidrules.StoreHostedMelee(dir, b); err != nil {
		t.Fatal(err)
	}
	bad := []byte(`{"schema":2}`)
	site := newHostedSite(t, serveSnapshot(bad, hostedTag(bad)))
	refreshHostedMelee(context.Background(), true, hostedClient(t, site.URL, true), dir, time.Minute)
	got, _ := os.ReadFile(filepath.Join(dir, "baseline-melee.json"))
	if !bytes.Equal(got, b) {
		t.Fatal("a refused download changed the cache")
	}
	if !strings.Contains(logs.String(), "melee") {
		t.Fatalf("no log line for the refusal: %q", logs.String())
	}
	assertNoSecrets(t, site.URL, logs.String())
}

func TestHostedMeleeRunsBeforeRaidRulesLoad(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	fetch := strings.Index(text, "refreshHostedMeleeAtStart()")
	rules := strings.Index(text, "_, _ = raidConfig()")
	if fetch < 0 || rules < 0 || fetch > rules {
		t.Fatal("the melee cells must be fetched before raid rules load")
	}
}
