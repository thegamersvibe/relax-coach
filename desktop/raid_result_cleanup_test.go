package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestRaidNoBossCleanupRefusesNonRegularSidecar(t *testing.T) {
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			game, _, bridge := raidOpeningFixture(t)
			bridge.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
			path := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raidBossBoundaryLog(t, false, true, true, 0), 0600); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			legacy := filepath.Join(dir, "night-20261209-e3b0c442.json")
			target := filepath.Join(t.TempDir(), "unrelated.json")
			if err := os.WriteFile(target, []byte("unrelated"), 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "directory" {
				if err := os.Mkdir(legacy, 0700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(target, legacy); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			html := raidCallHTML(t, bridge, "raidOpen", path)
			if !strings.Contains(html, "could not save raid results") || strings.Contains(html, "Night file saved:") {
				t.Fatal("unsafe cleanup was not visibly refused")
			}
			if !strings.Contains(html, `id="raid-ranked"`) {
				t.Error("nonregular sidecar dropped raid page")
			}
			if data, err := os.ReadFile(strings.TrimSuffix(legacy, ".json") + ".html"); err != nil || !bytes.Contains(data, []byte(`id="raid-ranked"`)) {
				t.Errorf("nonregular sidecar prevented page save: %v", err)
			}
			if _, err := os.Lstat(legacy); err != nil {
				t.Fatalf("removed non-regular sidecar: %v", err)
			}
			if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, []byte("unrelated")) {
				t.Fatal("changed symlink target", err)
			}
		})
	}
}
