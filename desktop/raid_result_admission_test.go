package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Keep the original listed-raid trash fixture as an explicit display-only
// control: admission requires a boss even when the instance is listed.
func TestRaidNoBossListedTrashRemainsDisplayOnly(t *testing.T) {
	game, _, bridge := raidOpeningFixture(t)
	bridge.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
	raw := raidBossBoundaryLog(t, true, false, false, 0)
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
	if len(p.Parsed.Skipped) != 0 || p.NonRaidLabel != "Unlisted instance run" || p.NightFile.Name != "" || p.NightFile.Bytes != nil || p.NoBossNight != "" || p.SavedNight != "" {
		t.Fatal("listed-raid trash must remain unknown and display-only")
	}
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Unknown runs must not claim or clean even an old app-owned basename.
	files := []string{"night-20261209-e3b0c442.json", "night-20261209-e3b0c442.html", "dungeon-20261209-e3b0c442.json", "notes.json"}
	for _, name := range files {
		if err := writeRaidArtifact(filepath.Join(dir, name), []byte("unchanged")); err != nil {
			t.Fatal(err)
		}
	}
	for _, method := range []string{"raidOpen", "raidPage", "raidNight"} {
		var page string
		switch method {
		case "raidOpen":
			page = raidCallHTML(t, bridge, method, path)
		case "raidNight":
			page = raidCallHTML(t, bridge, method, "0")
		default:
			page = raidCallHTML(t, bridge, method)
		}
		if !strings.Contains(page, "<h2>Unlisted instance run</h2>") || !strings.Contains(page, `id="raid-ranked"`) || strings.Contains(page, "first raid") || strings.Contains(page, "Night file saved:") || strings.Contains(page, "no completed boss fight: not uploaded") || strings.Contains(page, "could not save raid results") {
			t.Fatalf("%s changed display-only behavior", method)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != len(files) {
			t.Fatalf("%s changed results inventory: entries=%d err=%v", method, len(entries), err)
		}
		for _, name := range files {
			if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != "unchanged" {
				t.Fatalf("%s changed display-only artifact %s: %v", method, name, err)
			}
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("source log changed", err)
	}
}
