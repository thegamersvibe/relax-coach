package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// onDisk writes the files to a real folder, where links can be broken.
func onDisk(t *testing.T, files fstest.MapFS) string {
	t.Helper()
	dir := t.TempDir()
	for name, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// An eras folder without a readable index is a broken install, never "no
// table": the nights would silently be compared with another file.
func TestErasFolderNeedsIndex(t *testing.T) {
	t.Parallel()
	link := func(t *testing.T, target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Skip("no symlinks here:", err)
		}
	}
	for name, damage := range map[string]func(*testing.T, string){
		"no_index": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "eras", "index.json")); err != nil {
				t.Fatal(err)
			}
		},
		"broken_index_link": func(t *testing.T, dir string) {
			index := filepath.Join(dir, "eras", "index.json")
			if err := os.Remove(index); err != nil {
				t.Fatal(err)
			}
			link(t, filepath.Join(dir, "gone.json"), index)
		},
		"empty_folder": func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, "eras")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(dir, "eras"), 0700); err != nil {
				t.Fatal(err)
			}
		},
		"broken_folder_link": func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, "eras")); err != nil {
				t.Fatal(err)
			}
			link(t, filepath.Join(dir, "gone"), filepath.Join(dir, "eras"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files, _ := eraFiles(t)
			dir := onDisk(t, files)
			if c, err := cfg.Load(dir); err != nil || c.ErasSHA256() == "" {
				t.Fatalf("control: %v", err)
			}
			damage(t, dir)
			if c, err := cfg.Load(dir); c != nil || err == nil || !strings.Contains(err.Error(), "eras/index.json") {
				t.Fatalf("config=%v err=%v", c != nil, err)
			}
		})
	}
}

// With a table every night has its own file, so baseline-forever.json is not
// read; without one a broken file still stops the load.
func TestErasLeaveBaselineUnread(t *testing.T) {
	t.Parallel()
	files, _ := eraFiles(t)
	files["baseline-forever.json"] = &fstest.MapFile{Data: []byte("not json")}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatalf("a file nobody uses stopped the load: %v", err)
	}
	if got := c.ForRun(0, 0); got.Forever == nil || got.Forever.Version != "2026-02-01.1" {
		t.Fatalf("picked %+v", got.Forever)
	}
	for name := range files {
		if strings.HasPrefix(name, "eras/") {
			delete(files, name)
		}
	}
	if c, err := cfg.LoadFS(files); c != nil || err == nil {
		t.Fatal("a broken baseline loaded without a table")
	}
}

// Pin holds every run to one row and keeps the table's identity.
func TestPinHoldsOneRow(t *testing.T) {
	t.Parallel()
	files, _ := eraFiles(t)
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	const change = 1770148800000 // 2026-02-03T20:00:00Z
	if c.SameEra(change-1, change) || !c.SameEra(change, change+1) || !c.SameEra(0, change-1) {
		t.Fatal("SameEra")
	}
	pinned := c.Pin(change - 1)
	if got := pinned.ForRun(change+1000, 0); got.Forever.Version != "2026-02-01.1" || !pinned.SameEra(0, change) || pinned.ErasSHA256() != c.ErasSHA256() {
		t.Fatalf("pinned: %s", got.Forever.Version)
	}
	if got := c.ForRun(change, 0); got.Forever.Version != "2026-02-09.2" {
		t.Fatal("Pin changed the loaded config")
	}
}

// Counts the site cannot read exactly are refused, the largest safe one loads.
func TestForeverRefusesUnsafeCounts(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"kills", "entries"} {
		for value, ok := range map[string]bool{"9007199254740991": true, "9007199254740992": false, "9223372036854775807": false} {
			files := foreverFiles(t)
			var doc map[string]any
			if err := json.Unmarshal(files["baseline-forever.json"].Data, &doc); err != nil {
				t.Fatal(err)
			}
			list := map[string]string{"kills": "bosses", "entries": "cells"}[field]
			doc[list].([]any)[0].(map[string]any)[field] = json.Number(value)
			b, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			files["baseline-forever.json"] = &fstest.MapFile{Data: b}
			if _, err := cfg.LoadFS(files); (err == nil) != ok || !ok && !strings.Contains(err.Error(), field) && !strings.Contains(err.Error(), "bosses[0]") {
				t.Errorf("%s=%s: err=%v", field, value, err)
			}
		}
	}
}
