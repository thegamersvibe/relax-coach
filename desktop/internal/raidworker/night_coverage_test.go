package raidworker

import "testing"

func TestCoverageMetadataDifferencePaths(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after map[string]any
		want          string
	}{
		{"excluded", map[string]any{"excludedParts": []any{"utility"}}, map[string]any{}, "players[0].excludedParts"},
		{"reason", map[string]any{"night": map[string]any{"unrankedReason": "no second tank to compare with"}}, map[string]any{"night": map[string]any{}}, "players[0].night.unrankedReason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := map[string]any{"players": map[string]any{"P1-Synthetic": tc.before}}
			after := map[string]any{"players": map[string]any{"P1-Synthetic": tc.after}}
			got := firstNightDifference("", before, after, false)
			if got != tc.want || !validDifferenceField(got) {
				t.Fatalf("difference=%q want=%q", got, tc.want)
			}
		})
	}
}
