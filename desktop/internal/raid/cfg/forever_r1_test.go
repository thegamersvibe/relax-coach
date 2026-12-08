package cfg_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestForeverSnapshotCannotSetThreshold(t *testing.T) {
	t.Parallel()
	for _, value := range []any{1, 15, 30, nil} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			files := foreverFiles(t)
			var snapshot map[string]any
			if err := json.Unmarshal(files["baseline-forever.json"].Data, &snapshot); err != nil {
				t.Fatal(err)
			}
			snapshot["min_entries"] = value
			var err error
			files["baseline-forever.json"].Data, err = json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			got, err := cfg.LoadFS(files)
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !errors.Is(err, cfg.ErrForeverSnapshotThreshold) {
				t.Fatalf("snapshot threshold must be a named refusal: %v", err)
			}
		})
	}
}

func TestForeverSnapshotThresholdAnyCase(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"min_entries", "MIN_ENTRIES", "Min_Entries", "min_Entries", "mIn_eNtRiEs"} {
		t.Run(key, func(t *testing.T) {
			files := foreverFiles(t)
			var snapshot map[string]any
			if err := json.Unmarshal(files["baseline-forever.json"].Data, &snapshot); err != nil {
				t.Fatal(err)
			}
			snapshot[key] = 15
			var err error
			files["baseline-forever.json"].Data, err = json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			got, err := cfg.LoadFS(files)
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !errors.Is(err, cfg.ErrForeverSnapshotThreshold) || strings.Contains(err.Error(), "unknown field") {
				t.Fatalf("case variant of the snapshot threshold must be the named refusal: %v", err)
			}
		})
	}
}

func TestForeverLoaderRefusalGuards(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, field string
		change      func(map[string]any)
	}{
		{"wrong schema", "schema", func(v map[string]any) { v["schema"] = 2 }},
		{"source name", "source", func(v map[string]any) { v["source"].(map[string]any)["name"] = "Other Source" }},
		{"damage mode", "damageMode", func(v map[string]any) {
			v["source"].(map[string]any)["filters"].(map[string]any)["damageMode"] = "boss-only"
		}},
		{"duplicate boss", "bosses[3]", func(v map[string]any) {
			v["bosses"] = append(v["bosses"].([]any), map[string]any{"bossId": 42, "name": "Duplicate Target", "kills": 1, "encounterId": nil})
		}},
		{"ambiguous encounter", "encounterId", func(v map[string]any) { v["bosses"].([]any)[2].(map[string]any)["encounterId"] = 3062 }},
		{"unknown cell boss", "bossId", func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["bossId"] = 999 }},
		{"p75 below median", "p75", func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["p75"] = 199 }},
		{"duplicate unmapped cell", "duplicate cell", func(v map[string]any) { v["cells"] = append(v["cells"].([]any), v["cells"].([]any)[2]) }},
		{"duplicate mapped profile", "duplicate mapped cell", func(v map[string]any) {
			copy := map[string]any{}
			for k, value := range v["cells"].([]any)[0].(map[string]any) {
				copy[k] = value
			}
			copy["spec"] = "Alternative Fury"
			v["cells"] = append(v["cells"].([]any), copy)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := foreverFiles(t)
			if _, err := cfg.LoadFS(files); err != nil {
				t.Fatal("invalid positive control", err)
			}
			var snapshot map[string]any
			if err := json.Unmarshal(files["baseline-forever.json"].Data, &snapshot); err != nil {
				t.Fatal(err)
			}
			tc.change(snapshot)
			var err error
			files["baseline-forever.json"].Data, err = json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			got, err := cfg.LoadFS(files)
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("expected named %s refusal, got %v", tc.field, err)
			}
		})
	}
}

func TestForeverSnapshotNeedsConfiguredPolicy(t *testing.T) {
	t.Parallel()
	files := foreverFiles(t)
	var scoring map[string]any
	if err := json.Unmarshal(files["scoring.json"].Data, &scoring); err != nil {
		t.Fatal(err)
	}
	delete(scoring, "forever_baseline")
	var err error
	files["scoring.json"].Data, err = json.Marshal(scoring)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cfg.LoadFS(files)
	if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "policy not configured") {
		t.Fatalf("missing policy not refused: %v", err)
	}
	delete(files, "baseline-forever.json")
	if _, err := cfg.LoadFS(files); err != nil {
		t.Fatal("legacy rules without snapshot must load", err)
	}
}

func TestForeverConfigOwnsThreshold(t *testing.T) {
	t.Parallel()
	for _, minimum := range []int{1, 15, 16, 30} {
		t.Run(fmt.Sprint(minimum), func(t *testing.T) {
			files := foreverFiles(t)
			var scoring map[string]any
			if err := json.Unmarshal(files["scoring.json"].Data, &scoring); err != nil {
				t.Fatal(err)
			}
			scoring["forever_baseline"].(map[string]any)["min_entries"] = minimum
			var err error
			files["scoring.json"].Data, err = json.Marshal(scoring)
			if err != nil {
				t.Fatal(err)
			}
			got, err := cfg.LoadFS(files)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, ok := got.ForeverCell(3062, "WARRIOR.fury", "dps"); ok != (minimum <= 15) {
				t.Fatal("configured minimum ignored")
			}
		})
	}
}
