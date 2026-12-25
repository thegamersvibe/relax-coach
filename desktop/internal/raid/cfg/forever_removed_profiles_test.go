package cfg_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func foreverWithCells(t *testing.T, extra ...map[string]any) fstest.MapFS {
	t.Helper()
	files := mapConfig(t)
	raw, err := os.ReadFile("testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	cells := doc["cells"].([]any)
	for _, c := range extra {
		cells = append(cells, c)
	}
	doc["cells"] = cells
	if raw, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	return files
}

func profileCell(class, spec, profile string) map[string]any {
	return map[string]any{"bossId": 42, "metric": "dps", "class": class, "spec": spec, "profile": profile, "median": 300, "p75": 350, "entries": 20}
}

// Only the five former ids are forgiven, and only as they were valid before.
func TestForeverRemovedProfilesStayStrictOtherwise(t *testing.T) {
	t.Parallel()
	if _, err := cfg.LoadFS(foreverWithCells(t, profileCell("PALADIN", "Shockadin", "PALADIN.shockadin"))); err != nil {
		t.Fatalf("former profile refused: %v", err)
	}
	for name, cells := range map[string][]map[string]any{
		"unknown profile":                {profileCell("PALADIN", "Gladiator", "PALADIN.gladiator")},
		"former profile, wrong class":    {profileCell("MAGE", "Shockadin", "PALADIN.shockadin")},
		"former profile in another case": {profileCell("PALADIN", "Shockadin", "paladin.Shockadin")},
		"former profile mapped twice":    {profileCell("PALADIN", "Shockadin", "PALADIN.shockadin"), profileCell("PALADIN", "Shock", "PALADIN.shockadin")},
	} {
		_, err := cfg.LoadFS(foreverWithCells(t, cells...))
		if !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "profile") {
			t.Errorf("%s: err=%v, want a profile refusal", name, err)
		}
	}
}
