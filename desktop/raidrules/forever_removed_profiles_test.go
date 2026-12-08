package raidrules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A baseline file written before the five gearing-style profiles were removed
// may still map cells to them. It was valid then, so it must still load: those
// cells become unmapped and every other cell keeps calibrating.
func TestBaselineWithRemovedProfilesStillLoads(t *testing.T) {
	raw, err := os.ReadFile("../internal/raid/cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	removed := [][2]string{{"PALADIN", "shockadin"}, {"SHAMAN", "enhancement_tank"},
		{"MAGE", "battlemage_frost"}, {"MAGE", "battlemage_fire"}, {"MAGE", "battlemage_arcane"}}
	cells := doc["cells"].([]any)
	before := len(cells)
	for _, r := range removed {
		cells = append(cells, map[string]any{"bossId": 42, "metric": "dps", "class": r[0], "spec": r[1],
			"profile": r[0] + "." + r[1], "median": 300, "p75": 350, "entries": 20})
	}
	doc["cells"] = cells
	mixed, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "baseline-forever.json")
	if err = os.WriteFile(path, mixed, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := cachedWithBaseline(embedded, func() (string, error) { return path, nil })()
	if err != nil {
		t.Fatalf("a baseline naming removed profiles disabled the raid rules: %v", err)
	}
	if cell, _, ok := got.ForeverCell(3062, "WARRIOR.fury", "dps"); !ok || cell.Median != 200 {
		t.Fatalf("the unrelated cell is no longer usable: %+v ok=%v", cell, ok)
	}
	if len(got.Forever.Cells) != before+len(removed) {
		t.Fatalf("cells=%d, want %d: only the mapping goes, the cell stays", len(got.Forever.Cells), before+len(removed))
	}
	for i, r := range removed {
		id := r[0] + "." + r[1]
		if _, _, ok := got.ForeverCell(3062, id, "dps"); ok {
			t.Errorf("%s still calibrates", id)
		}
		cell := got.Forever.Cells[before+i]
		if cell.Profile != nil || cell.Class != r[0] || cell.Spec != r[1] || cell.Median != 300 {
			t.Errorf("%s: cell=%+v, want the same cell with no profile", id, cell)
		}
	}
}
