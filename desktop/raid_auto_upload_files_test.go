package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestRaidAutoUploadGroupsOnlyWrittenRaids(t *testing.T) {
	for _, refuseFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "mixed", true: "one_refusal"}[refuseFirst], func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, first := raidAutoLog(t, game)
			second := bytes.ReplaceAll(first, []byte("12/9/2026"), []byte("12/10/2026"))
			dungeon := bytes.ReplaceAll(first, []byte("12/9/2026"), []byte("12/11/2026"))
			dungeon = bytes.ReplaceAll(dungeon, []byte("ZONE_CHANGE,99,"), []byte("ZONE_CHANGE,88,"))
			dungeon = bytes.ReplaceAll(dungeon, []byte(",10,99"), []byte(",10,88"))
			raw := append(append(append([]byte{}, first...), second...), dungeon...)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			raidAutoQuiet(t, path)
			b.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}, {ID: 88, Name: "Training Dungeon", Kind: "dungeon"}}
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != 3 || !pages[2].Dungeon {
				t.Fatalf("fixture must have two raids and a dungeon: %d %v", len(pages), err)
			}
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			if refuseFirst {
				// No bytes were written for this night, despite an encoded File.
				if err := os.MkdirAll(filepath.Join(dir, pages[0].NightFile.Name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			m, f, stateDir := raidAutoUploads(t, b, true, true)
			html := raidCallHTML(t, b, "raidOpen", path)
			if !strings.Contains(html, `id="raid-ranked"`) || refuseFirst && !strings.Contains(html, "could not save raid results:") {
				t.Fatal("local page/refusal lost")
			}
			_, in := raidAutoQueued(t, stateDir)
			want := []string{}
			for i, p := range pages[:2] {
				if refuseFirst && i == 0 {
					continue
				}
				var header struct{ NightID string }
				if json.Unmarshal(p.NightFile.Bytes, &header) != nil {
					t.Fatal("invalid fixture file")
				}
				want = append(want, header.NightID)
			}
			if len(in.Nights) != len(want) {
				t.Fatalf("queue lost or admitted a night: %d, want %d", len(in.Nights), len(want))
			}
			m.Start()
			raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
			f.mu.Lock()
			defer f.mu.Unlock()
			got := f.manifests[raidUploadHash(raw)].NightIDs
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") || len(f.nights) != len(want) || !bytes.Equal(f.raw[raidUploadHash(raw)], raw) {
				t.Fatal("multi-night upload was not grouped/filter-correct", got, want)
			}
		})
	}
}

func TestRaidAutoUploadQueueRefusalKeepsPage(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil || len(pages) != 1 {
		t.Fatal(err)
	}
	m, f, stateDir := raidAutoUploads(t, b, true, true)
	if err := os.Mkdir(filepath.Join(stateDir, "upload-state.json"), 0700); err != nil {
		t.Fatal(err)
	}
	html := raidCallHTML(t, b, "raidOpen", path)
	if !strings.Contains(html, `id="raid-ranked"`) || !strings.Contains(html, "Night file saved:") || !strings.Contains(html, "Guild upload not queued:") || m.Status().Pending != 0 {
		t.Fatal("queue refusal lost local output or was hidden", html)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
		t.Fatal("raw source changed", err)
	}
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	if after, err := os.ReadFile(filepath.Join(dir, pages[0].NightFile.Name)); err != nil || !bytes.Equal(after, pages[0].NightFile.Bytes) {
		t.Fatal("local night file lost", err)
	}
	localPage := filepath.Join(dir, strings.TrimSuffix(pages[0].NightFile.Name, ".json")+".html")
	if after, err := os.ReadFile(localPage); err != nil || !bytes.Contains(after, []byte(`id="raid-ranked"`)) {
		t.Fatal("local saved officer page lost", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 0 {
		t.Fatal("refused queue made site calls", f.calls)
	}
}
