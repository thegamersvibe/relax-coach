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

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
)

func TestRaidEveryScoreSavesNightBesideOfficerPage(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
	raidOpeningLog(t, log, 99, 88)
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	for _, method := range []string{"raidOpen", "raidPage", "raidNight"} {
		var html string
		if method == "raidNight" {
			html = raidCallHTML(t, b, method, "1")
		} else if method == "raidOpen" {
			html = raidCallHTML(t, b, method, log)
		} else {
			html = raidCallHTML(t, b, method)
		}
		files, err := filepath.Glob(filepath.Join(dir, "night-*.json"))
		if err != nil || len(files) != 2 {
			t.Fatalf("%s saved %v, err=%v; page=%s", method, files, err, html)
		}
		if !strings.Contains(html, "Night file saved:") {
			t.Fatal("saved location not shown")
		}
		for _, path := range files {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var v map[string]any
			if err = json.Unmarshal(data, &v); err != nil {
				t.Fatal(err)
			}
			source := v["sourceLog"].(map[string]any)
			if source["sha256"] != fmt.Sprintf("%x", sha256.Sum256(raw)) || source["bytes"] != float64(len(raw)) {
				t.Fatal("source must cover whole raw file", source)
			}
			officer, err := os.ReadFile(strings.TrimSuffix(path, ".json") + ".html")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(officer, []byte("<!doctype html>")) || !bytes.Contains(officer, []byte("Scoring ")) {
				t.Fatal("officer page not saved")
			}
			if bytes.Contains(officer, []byte(log)) {
				t.Fatal("local log path stored in officer page")
			}
			// Prove each later scoring invocation replaces both outputs, not merely
			// that an old file exists from the first open.
			if err = os.WriteFile(path, []byte("stale"), 0600); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(strings.TrimSuffix(path, ".json")+".html", []byte("stale"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	after, err := os.ReadFile(log)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("source changed")
	}
}

func TestRaidSaveFailureIsVisible(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
	raidOpeningLog(t, path, 99)
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	saveErr := os.MkdirAll(dir, 0700)
	if saveErr == nil {
		t.Fatal("fixture must produce an OS save error")
	}
	html := raidCallHTML(t, b, "raidOpen", path)
	if !strings.Contains(html, saveErr.Error()) {
		t.Error("on-screen report lost the OS save error")
	}
	if !strings.Contains(html, `<p role="alert">could not save raid results: `) {
		t.Error("save refusal is not announced as an alert")
	}
	if strings.Count(html, saveErr.Error()) != 1 {
		t.Error("on-screen report repeats the same OS save error")
	}
	if !strings.Contains(html, "could not save raid results") || strings.Contains(html, "Night file saved:") {
		t.Fatal("write failure hidden", html)
	}
	if !strings.Contains(html, `id="raid-ranked"`) {
		t.Fatal("write failure dropped raid page")
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(dir), "raid-pages", "*.html"))
	if err != nil || len(files) != 1 {
		t.Fatalf("blocked raids folder prevented independent page save: %v %v", files, err)
	}
	officer, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{filepath.Dir(configPath()), "could not save"} {
		if bytes.Contains(officer, []byte(private)) {
			t.Errorf("standalone page contains local save details: %q", private)
		}
	}
}

func TestRaidNightFileUsesExactScoredSnapshot(t *testing.T) {
	run := raidPageFixture()
	c := raidPrepConfig(t)
	p, err := buildRaidPage(run, logfmt.ParseReport{}, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err = json.Unmarshal(p.NightFile.Bytes, &v); err != nil {
		t.Fatal(err)
	}
	for _, rows := range [][]raidPlayerView{p.Ranked, p.Provisional, p.Unscored} {
		for _, row := range rows {
			player := v["players"].(map[string]any)[row.Name].(map[string]any)
			total := player["night"].(map[string]any)
			if total["coverage"] != float64(row.Coverage)/100 {
				t.Fatal("coverage changed", total, row)
			}
			if row.Score == "not enough data" {
				if total["score"] != nil {
					t.Fatal("invented score")
				}
			} else if fmt.Sprintf("%.1f", total["score"]) != row.Score {
				t.Fatal("score changed", total, row)
			}
			if row.Rank == "" {
				if total["rank"] != nil {
					t.Fatal("invented rank")
				}
			} else if fmt.Sprint(total["rank"]) != row.Rank {
				t.Fatal("rank changed", total, row)
			}
		}
	}
}
