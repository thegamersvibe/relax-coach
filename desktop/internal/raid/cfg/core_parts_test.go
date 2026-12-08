package cfg_test

import (
	"reflect"
	"testing"
)

func TestCorePartsSnapshot(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	want := map[string][]string{"dps": {"output"}, "healer": {"output"}, "tank": {"mechanics"}}
	if !reflect.DeepEqual(c.Scoring.CoreParts, want) {
		t.Fatal("core default differs from the ruling")
	}
	snapshot := c.Snapshot()
	c.Scoring.CoreParts["healer"][0] = "utility"
	delete(c.Scoring.CoreParts, "tank")
	snapshot.Scoring.CoreParts["dps"][0] = "activity"
	if !reflect.DeepEqual(c.Snapshot().Scoring.CoreParts, want) {
		t.Fatal("core lists alias validated configuration")
	}
}

func TestCorePartsConfig(t *testing.T) {
	t.Parallel()
	valid := map[string]any{"dps": []string{"output"}, "healer": []string{"output"}, "tank": []string{"mechanics"}}
	for _, tc := range []struct {
		name  string
		value any
		ok    bool
	}{
		{"valid", valid, true},
		{"multiple", map[string]any{"dps": []string{"output"}, "healer": []string{"output", "activity"}, "tank": []string{"mechanics"}}, true},
		{"missing_role", map[string]any{"dps": []string{"output"}, "healer": []string{"output"}}, false},
		{"unknown_role", map[string]any{"dps": []string{"output"}, "healer": []string{"output"}, "tank": []string{"mechanics"}, "other": []string{"output"}}, false},
		{"empty", map[string]any{"dps": []string{}, "healer": []string{"output"}, "tank": []string{"mechanics"}}, false},
		{"unknown_part", map[string]any{"dps": []string{"other"}, "healer": []string{"output"}, "tank": []string{"mechanics"}}, false},
		{"duplicate", map[string]any{"dps": []string{"output", "output"}, "healer": []string{"output"}, "tank": []string{"mechanics"}}, false},
		{"null", nil, false},
		{"wrong_shape", []string{"output"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyScoringData(t)
			change(t, dir, "scoring.json", func(d map[string]any) { d["core_parts"] = tc.value })
			if !tc.ok {
				refusedField(t, dir, "scoring.json", "core_parts")
				return
			}
			c := load(t, dir)
			if !reflect.ValueOf(c.Scoring).FieldByName("CoreParts").IsValid() {
				t.Fatal("missing CoreParts")
			}
		})
	}
	t.Run("required", func(t *testing.T) {
		dir := copyScoringData(t)
		change(t, dir, "scoring.json", func(d map[string]any) { delete(d, "core_parts") })
		refusedField(t, dir, "scoring.json", "core_parts")
	})
}
