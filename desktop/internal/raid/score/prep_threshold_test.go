package score_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// prepWeightsConfig loads the shipped rules through the loader with only the
// preparation measure weights changed, so the weights are ones the loader
// accepts.
func prepWeightsConfig(t *testing.T, weights map[string]float64) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	var doc map[string]any
	if err := json.Unmarshal(files["scoring.json"].Data, &doc); err != nil {
		t.Fatal(err)
	}
	doc["measure_weights"].(map[string]any)["preparation"] = weights
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files["scoring.json"] = &fstest.MapFile{Data: b}
	c, err := loadRules(t, files, nil)
	if err != nil {
		t.Fatalf("the loader refuses the weights %v: %v", weights, err)
	}
	return c.Snapshot()
}

// scoreSafely scores the night and fails the test, instead of crashing it,
// when score.Score panics.
func scoreSafely(t *testing.T, f model.Fight, reports []model.PrepReport, c cfg.Config) (night []model.NightScore) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("score.Score panics on loader-accepted weights: %v", r)
		}
	}()
	return score.Score([]model.Fight{f}, nil, reports, c)
}

// Accepted weights whose measured share falls just under one hundredth once
// normalised over their actual total: the part stays unmeasured (no rounding
// up) and the night is scored, never a panic (review of #133, round 2,
// finding 1).
func TestPrepPartJustUnderOneHundredthIsUnmeasured(t *testing.T) {
	c := prepWeightsConfig(t, map[string]float64{"stock": 0, "bag_gear": 0, "enchants": 1, "used": 99.0000000005})
	f := fixture("tank")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID)}
	night := scoreSafely(t, f, nil, c)
	if p := part(t, night[0], "preparation"); p.Tenths.Present || p.Coverage != 0 {
		t.Fatalf("preparation = %v at %d, want unmeasured at 0 (under one hundredth)", p.Tenths, p.Coverage)
	}
}

// The one-hundredth floor is checked over the weight left once absent
// measures leave: stock alone measured (0.5 of the weight, the rest an
// absent enchants measure) is the whole part, shown at 100% (review of #133,
// round 2, finding 2).
func TestPrepPartThresholdAppliesAfterTheRescale(t *testing.T) {
	c := prepWeightsConfig(t, map[string]float64{"stock": 0.5, "bag_gear": 0, "enchants": 99.5, "used": 0})
	f := fixture("dps")
	night := scoreSafely(t, f, []model.PrepReport{stock(f.Players[0])}, c)
	p := part(t, night[0], "preparation")
	if p.Evidence.Counts["measured.stock"] != 1 {
		t.Fatalf("fixture: stock not measured: %v", p.Evidence.Counts)
	}
	if !p.Tenths.Present || p.Coverage != 100 {
		t.Fatalf("preparation = %v at %d, want present at 100", p.Tenths, p.Coverage)
	}
}

// A ticked and measured "used" keeps its weight: with the shipped weights,
// used and enchants measured and no report, preparation covers half the part
// (review of #133, round 2, finding 3: mutant 278).
func TestMeasuredUsedKeepsItsWeight(t *testing.T) {
	c := usedConfig(t, usedRules())
	f := fixture("tank")
	f.Classes = map[string]string{f.Players[0].ID: "WARRIOR"}
	f.Combatants = []model.Combatant{pull(f.Players[0].ID, "0", auraFlask)}
	p := part(t, score.Score([]model.Fight{f}, nil, nil, c)[0], "preparation")
	if p.Evidence.Counts["measured.used"] != 1 || p.Evidence.Counts["measured.enchants"] != 1 {
		t.Fatalf("fixture: used and enchants must be measured: %v", p.Evidence.Counts)
	}
	if p.Coverage != 50 {
		t.Fatalf("preparation coverage %d, want 50 (used and enchants of the four quarters)", p.Coverage)
	}
}
