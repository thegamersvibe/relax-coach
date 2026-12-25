package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// snapshotConfig is the shipped rules with raw as baseline-forever.json.
func snapshotConfig(t *testing.T, raw []byte) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../rules/raid/*.json")
	if err != nil || len(names) == 0 {
		t.Fatal("rules", err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// outputBaselines maps player/fight to each fight's output part baseline.
func outputBaselines(t *testing.T, night []byte) map[string]string {
	t.Helper()
	var doc struct {
		Players map[string]struct {
			Fights map[string]struct {
				Parts map[string]struct {
					Baseline *string `json:"baseline"`
				} `json:"parts"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(night, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for player, p := range doc.Players {
		for fight, f := range p.Fights {
			if part, ok := f.Parts["output"]; ok && part.Baseline != nil {
				out[player+"/"+fight] = *part.Baseline
			}
		}
	}
	return out
}

var contentHash = regexp.MustCompile(`"contentHash":"[0-9a-f]{64}"`)

// A night scored with the shared Warcraft Logs fixture writes
// external:warcraft-logs:<date> on every output part that the same night
// scored with the shared Forever Logs fixture attributes to forever-logs, and
// nowhere else; apart from that label (and the content hash) the two night
// files are the same bytes: only the attribution moves.
func TestRaidNightWarcraftLogsBaselineEveryOutputPart(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("raidrules", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	night := func(raw []byte) []byte {
		c := snapshotConfig(t, raw)
		pages, err := readRaidPagesChecked(t, absorbSwitchLog(t, c, 0), nil, c)
		if err != nil || len(pages) != 1 {
			t.Fatalf("pages=%d err=%v", len(pages), err)
		}
		return pages[0].NightFile.Bytes
	}
	fl := night(read("forever-snapshot-v1.json"))
	wcl := night(read("forever-snapshot-wcl-v1.json"))
	const flLabel, wclLabel = "external:forever-logs:2026-12-01", "external:warcraft-logs:2026-12-02"
	flParts, wclParts := outputBaselines(t, fl), outputBaselines(t, wcl)
	external := 0
	for key, label := range flParts {
		want := label
		if label == flLabel {
			want, external = wclLabel, external+1
		}
		if wclParts[key] != want {
			t.Fatalf("%s: Forever Logs night %q, Warcraft Logs night %q", key, label, wclParts[key])
		}
	}
	if external == 0 || len(wclParts) != len(flParts) {
		t.Fatalf("fixture: %d external output parts, %d/%d parts", external, len(wclParts), len(flParts))
	}
	if bytes.Contains(wcl, []byte("external:forever-logs")) {
		t.Fatal("a Warcraft Logs night carries the forever-logs label")
	}
	mask := func(b []byte) []byte { return contentHash.ReplaceAll(b, []byte(`"contentHash":""`)) }
	if !bytes.Equal(mask(bytes.ReplaceAll(wcl, []byte(wclLabel), []byte(flLabel))), mask(fl)) {
		t.Fatal("the Warcraft Logs night differs from the Forever Logs night beyond the attribution")
	}
}
