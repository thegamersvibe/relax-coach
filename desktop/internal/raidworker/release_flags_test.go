package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
)

// The worker writes the same night file as the app, so the 1.9.4 identity and
// coverage switches must reach its production writer too (engine.go), or a
// worker re-score of an app 1.9.4 night would differ. The test reads Analyze's
// output and never sets a reader flag itself.
func TestEngineNightCarriesSpecsAndCoverageDetail(t *testing.T) {
	c := workerAbsorbConfig(t)
	runs, err := Analyze(context.Background(), bytes.NewReader(workerAbsorbLog(t, c, 0)), c)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	var night struct {
		Players map[string]struct {
			ExcludedParts []string `json:"excludedParts"`
			Fights        map[string]struct {
				ExcludedParts []string `json:"excludedParts"`
				Parts         struct {
					Output struct {
						Baseline        *string `json:"baseline"`
						BaselineEntries *int64  `json:"baselineEntries"`
					} `json:"output"`
				} `json:"parts"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(runs[0].Night.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	p, ok := night.Players["AbsorbswitchA-Example"]
	if !ok || len(p.Fights) != 1 {
		t.Fatalf("worker night has no healer with one fight: %v", ok)
	}
	if !slices.Contains(p.ExcludedParts, "utility") {
		t.Fatalf("worker night player excludedParts=%v", p.ExcludedParts)
	}
	for _, row := range p.Fights {
		if !slices.Contains(row.ExcludedParts, "utility") {
			t.Fatalf("worker night fight excludedParts=%v", row.ExcludedParts)
		}
		out := row.Parts.Output
		if out.Baseline == nil || *out.Baseline != "external:forever-logs:2026-01-02" || out.BaselineEntries == nil || *out.BaselineEntries <= 0 {
			t.Fatalf("worker night output baseline=%v entries=%v", out.Baseline, out.BaselineEntries)
		}
	}
}
