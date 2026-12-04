package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Linked profile ancestors are normal; only the raids folder and final files
// are required to be plain. Exercise opening and every re-score, not just I/O.
func TestRaidLinkedAncestorSavesAndOpens(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	real := t.TempDir()
	alias := filepath.Join(t.TempDir(), "profile")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	t.Setenv("APPDATA", alias)
	t.Setenv("XDG_CONFIG_HOME", alias)
	log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
	raidOpeningLog(t, log, 99)
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []struct{ method, arg string }{{"raidOpen", log}, {"raidPage", ""}, {"raidNight", "0"}} {
		var html string
		if action.method == "raidPage" {
			html = raidCallHTML(t, b, action.method)
		} else {
			html = raidCallHTML(t, b, action.method, action.arg)
		}
		if !strings.Contains(html, `id="raid-ranked"`) || !strings.Contains(html, "Night file saved:") || strings.Contains(html, "could not save raid results") {
			t.Fatalf("%s lost linked-profile page/save: %s", action.method, html)
		}
		dir := filepath.Join(filepath.Dir(configPath()), "raids")
		files, err := filepath.Glob(filepath.Join(dir, "night-*.json"))
		if err != nil || len(files) != 1 {
			t.Fatalf("night not saved: %v %v", files, err)
		}
		page := strings.TrimSuffix(files[0], ".json") + ".html"
		if data, err := os.ReadFile(page); err != nil || !bytes.Contains(data, []byte(`id="raid-ranked"`)) {
			t.Fatalf("officer page not saved: %v", err)
		}
		for _, path := range []string{files[0], page} {
			if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if after, err := os.ReadFile(log); err != nil || !bytes.Equal(after, raw) {
		t.Fatalf("source changed: %v", err)
	}
}

func TestRaidArtifactParentIdentity(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "profile")
	dir := filepath.Join(real, "raids")
	if err := os.MkdirAll(filepath.Join(real, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "PROFILE")
	if runtime.GOOS != "windows" {
		// Linux is case-sensitive: this covers same-directory identity through
		// a differently spelled linked ancestor and '..', not Windows case/8.3
		// normalization. Windows exercises its native case-insensitive spelling.
		if err := os.Symlink(real, alias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	spelled := alias + string(os.PathSeparator) + "child" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "raids"
	one, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	two, err := os.Stat(spelled)
	if err != nil || !os.SameFile(one, two) {
		t.Fatalf("fixture is not the same directory: %v", err)
	}
	for _, parent := range []string{dir, spelled} {
		target := filepath.Join(parent, "night-synthetic.json")
		if _, err := raidArtifactTarget(spelled, target, nil); err != nil {
			t.Fatalf("same-directory spelling refused: %v", err)
		}
		if err := writeRaidArtifact(target, []byte("synthetic")); err != nil {
			t.Fatal(err)
		}
		if info, err := raidArtifactTarget(spelled, target, nil); err != nil || info == nil {
			t.Fatalf("existing same-directory file refused: %v", err)
		}
	}
	if _, err := raidArtifactTarget(dir, filepath.Join(root, "outside.json"), nil); err == nil {
		t.Fatal("different parent admitted")
	}
}
