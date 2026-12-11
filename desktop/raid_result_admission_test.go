package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Admission still requires a boss, even in a listed raid. The local page and
// no-upload notice do not promote that unknown run into raid scoring/history.
func TestRaidNoBossListedTrashSavesLocalPage(t *testing.T) {
	game, _, bridge := raidOpeningFixture(t)
	bridge.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
	// Six players: a listed raid's small-group run reads as unlisted, with no notice.
	raw := raidListedTrashLog(t, 6)
	path := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(bytes.NewReader(raw), nil, bridge.raidRules)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	p := pages[0]
	const name = "night-20261209-e3b0c442.json"
	const notice = "no completed boss fight: not uploaded"
	if len(p.Parsed.Skipped) != 0 || p.NonRaidLabel != "Unlisted instance run" || p.NightFile.Name != "" || p.NightFile.Bytes != nil || p.NoBossNight != name || p.SavedNight != "" {
		t.Fatal("listed-raid trash must stay unknown, with a local no-boss page")
	}
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	neighbors := []string{"night-20261208-e3b0c442.json", "night-20261209-12345678.json", "dungeon-20261209-e3b0c442.json", "notes.json"}
	for _, name := range neighbors {
		if err := writeRaidArtifact(filepath.Join(dir, name), []byte("unchanged")); err != nil {
			t.Fatal(err)
		}
	}
	jsonPath := filepath.Join(dir, name)
	htmlPath := strings.TrimSuffix(jsonPath, ".json") + ".html"
	for _, method := range []string{"raidOpen", "raidPage", "raidNight"} {
		if err := writeRaidArtifact(jsonPath, raidLegacyNightBytes(t, "raid")); err != nil {
			t.Fatal(err)
		}
		if err := writeRaidArtifact(htmlPath, []byte("stale page")); err != nil {
			t.Fatal(err)
		}
		var page string
		switch method {
		case "raidOpen":
			page = raidCallHTML(t, bridge, method, path)
		case "raidNight":
			page = raidCallHTML(t, bridge, method, "0")
		default:
			page = raidCallHTML(t, bridge, method)
		}
		if !strings.Contains(page, "<h2>Unlisted instance run</h2>") || !strings.Contains(page, `id="raid-ranked"`) || strings.Contains(page, "first raid") || strings.Contains(page, "Night file saved:") || !strings.Contains(page, notice) || strings.Contains(page, "could not save raid results") {
			t.Fatalf("%s lost the local notice or changed admission", method)
		}
		if _, err := os.Stat(jsonPath); !os.IsNotExist(err) {
			t.Fatalf("%s retained stale sidecar: %v", method, err)
		}
		saved, err := os.ReadFile(htmlPath)
		if err != nil || !bytes.Contains(saved, []byte(notice)) || !bytes.Contains(saved, []byte("Unlisted instance run")) || bytes.Contains(saved, []byte("first raid")) {
			t.Fatalf("%s local page not replaced: %v", method, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != len(neighbors)+1 {
			t.Fatalf("%s changed results inventory: entries=%d err=%v", method, len(entries), err)
		}
		for _, name := range neighbors {
			if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != "unchanged" {
				t.Fatalf("%s changed neighbor %s: %v", method, name, err)
			}
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("source log changed", err)
	}
}
