package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Synthetic version-one legacy sidecar: keep the writer's canonical projection,
// but give the lone boss its pre-rule partial identity and empty-set night id.
func raidLegacyNightBytes(t *testing.T, kind string) []byte {
	t.Helper()
	c := raidPrepConfig(t)
	c.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: kind}}
	pages, err := readRaidPages(bytes.NewReader(raidBossBoundaryLog(t, false, true, false, 0)), nil, c)
	if err != nil || len(pages) != 1 {
		t.Fatalf("legacy fixture: %v", err)
	}
	raw := pages[0].NightFile.Bytes
	var v struct {
		NightID, ContentHash string
		Fights               []struct{ ID string }
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	raw = bytes.ReplaceAll(raw, []byte(v.NightID), []byte(fmt.Sprintf("%x", sha256.Sum256(nil))))
	raw = bytes.ReplaceAll(raw, []byte(v.Fights[0].ID), []byte("start:1"))
	raw = bytes.ReplaceAll(raw, []byte(`"partial":false`), []byte(`"partial":true`))
	raw = bytes.ReplaceAll(raw, []byte(v.ContentHash), []byte(strings.Repeat("0", 64)))
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	return bytes.Replace(raw, []byte(`"contentHash":"`+strings.Repeat("0", 64)), []byte(`"contentHash":"`+sum), 1)
}

func TestRaidNoBossCleanupProtectsSelectedArtifact(t *testing.T) {
	for _, alias := range []bool{false, true} {
		t.Run(fmt.Sprint(alias), func(t *testing.T) {
			accountConfigEnv(t)
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			name := "night-20261209-e3b0c442.json"
			target := filepath.Join(dir, name)
			data := raidLegacyNightBytes(t, "raid")
			if err := os.WriteFile(target, data, 0600); err != nil {
				t.Fatal(err)
			}
			selected := target
			if alias {
				selected = filepath.Join(t.TempDir(), "selected.log")
				if err := os.Link(target, selected); err != nil {
					t.Fatal(err)
				}
			}
			file, err := os.Open(selected)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			err = saveRaidPages([]raidPageModel{{NoBossNight: name}}, file)
			if err == nil || !strings.Contains(err.Error(), "selected combat log") {
				t.Errorf("source guard: %v", err)
			}
			if after, err := os.ReadFile(target); err != nil || !bytes.Equal(after, data) {
				t.Errorf("selected artifact changed: %v", err)
			}
		})
	}
}

func TestRaidNoBossCleanupProtectsPaths(t *testing.T) {
	for _, mode := range []string{"linked_folder", "linked_file", "foreign_regular", "tampered_sidecar", "selected_log", "selected_log_hardlink"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			b.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
			raw := raidBossBoundaryLog(t, false, true, true, 0)
			log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			if mode == "linked_folder" {
				if err := os.Symlink(outside, dir); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			} else if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "night-20261209-e3b0c442.json")
			protected := target
			data := raidLegacyNightBytes(t, "raid")
			want := "refusing linked raids directory"
			switch mode {
			case "linked_file":
				protected = filepath.Join(outside, "outside.json")
				if err := os.Symlink(protected, target); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
				want = "refusing to save non-regular night file"
			case "foreign_regular":
				data = []byte("unrelated file")
				want = "refusing to remove unrecognized night file"
			case "tampered_sidecar":
				data = bytes.Replace(data, []byte("Training Instance"), []byte("Other Instance"), 1)
				want = "refusing to remove unrecognized night file"
			case "selected_log":
				log, data = target, raw
				want = "refusing to change selected combat log"
			case "selected_log_hardlink":
				data = raw
				want = "refusing to change selected combat log"
			}
			if err := os.WriteFile(protected, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(log), 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "selected_log_hardlink" {
				if err := os.Link(target, log); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(log, raw, 0600); err != nil {
				t.Fatal(err)
			}
			html := raidCallHTML(t, b, "raidOpen", log)
			if !strings.Contains(html, "could not save raid results: "+want) || strings.Contains(html, "Night file saved:") {
				t.Errorf("missing plain refusal %q: %s", want, html)
			}
			if mode == "linked_file" {
				if info, err := os.Lstat(target); err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Errorf("cleanup removed or replaced linked file: %v", err)
				}
			}
			if after, err := os.ReadFile(protected); err != nil || !bytes.Equal(after, data) {
				t.Errorf("protected file changed: %v", err)
			}
			if after, err := os.ReadFile(log); err != nil || !bytes.Equal(after, raw) {
				t.Errorf("selected log changed: %v", err)
			}
			if !strings.Contains(html, `id="raid-ranked"`) {
				t.Error("cleanup refusal dropped raid page")
			}
			pagePath := strings.TrimSuffix(target, ".json") + ".html"
			if mode == "linked_folder" {
				if _, err := os.Stat(pagePath); !os.IsNotExist(err) {
					t.Errorf("unsafe save followed linked raids directory: %v", err)
				}
				pagePath = filepath.Join(filepath.Dir(dir), "raid-pages", filepath.Base(pagePath))
			}
			if data, err := os.ReadFile(pagePath); err != nil || !bytes.Contains(data, []byte(`id="raid-ranked"`)) || bytes.Contains(data, []byte("could not save")) {
				t.Errorf("cleanup refusal did not save officer page without local save errors: %v", err)
			}
		})
	}
}
