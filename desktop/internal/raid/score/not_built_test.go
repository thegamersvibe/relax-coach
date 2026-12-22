package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// No preparation reports and no configured avoidable mechanics, like the seed.
func TestNotBuiltCoverageMaxima(t *testing.T) {
	for _, tc := range []struct {
		name          string
		roles         []string
		lowHealing    bool
		before, after int
		ranked        bool
	}{
		{"dps", []string{"dps", "dps"}, false, 75, 84, true},
		{"healer_full", []string{"healer", "healer"}, true, 65, 82, true},
		{"healer_no_low_health", []string{"healer", "healer"}, false, 52, 66, true},
		{"tank_peers", []string{"tank", "tank"}, false, 53, 71, true},
		{"lone_tank", []string{"tank"}, false, 32, 51, false}, // output and activity leave (1.9.11 C2)
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(tc.roles...)
			if tc.lowHealing {
				for _, p := range f.Players {
					f.Events = append(f.Events, model.Event{TimeMs: 120000, InfoUnit: p.ID, HP: model.Some(40), HPMax: model.Some(100)}, mt.At(121000).Src(p).Dst(p).Heal(100, 0).Build())
				}
			}
			c := activity1104(lowHealthConfig(t))
			// A configured but unavailable measure retains the old denominator.
			c.Scoring.MeasureWeights["utility"] = map[string]float64{"future": 100}
			before := score.Score([]model.Fight{f}, nil, nil, c)[0]
			if before.Coverage != tc.before {
				t.Fatalf("before=%d want=%d", before.Coverage, tc.before)
			}
			delete(c.Scoring.MeasureWeights, "utility")
			after := score.Score([]model.Fight{f}, nil, nil, c)[0]
			if after.Coverage != tc.after || after.Fights[0].Coverage != tc.after || after.Rank.Present != tc.ranked {
				t.Fatalf("after fight/night=%d/%d ranked=%v want=%d/%v", after.Fights[0].Coverage, after.Coverage, after.Rank.Present, tc.after, tc.ranked)
			}
			if before.Tenths != after.Tenths {
				t.Fatal("normalizing coverage must not change the measured score")
			}
		})
	}
}

func TestNotBuiltUtilityAutoReturn(t *testing.T) {
	f := fixture("tank")
	before := score.Score([]model.Fight{f}, nil, nil, config(t))[0]
	// Like the coverage maxima above, exercise the engine's generic
	// mechanism on a detached snapshot. Loaders forbid this setting
	// while Utility is add-only (TestA05UtilityLoader).
	c := config(t)
	c.Scoring.MeasureWeights["utility"] = map[string]float64{"future": 100}
	after := score.Score([]model.Fight{f}, nil, nil, c)[0]
	if !part(t, before, "utility").NotBuilt || before.Coverage != 51 || part(t, after, "utility").NotBuilt || after.Coverage != 32 || before.Tenths != after.Tenths {
		t.Fatal("a configured utility measure must automatically rejoin the denominator, without inventing a score")
	}
	delete(c.Scoring.MeasureWeights, "utility")
	restored := score.Score([]model.Fight{f}, nil, nil, c)[0]
	if !part(t, restored, "utility").NotBuilt || restored.Coverage != before.Coverage {
		t.Fatal("removing the last configured measure must exclude utility again")
	}
}

func TestNotBuiltCoreKeepsItsWeight(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS.Output, c.Scoring.Weights.DPS.Activity = 50, 50
	c.Scoring.Weights.DPS.Mechanics, c.Scoring.Weights.DPS.Utility, c.Scoring.Weights.DPS.Preparation = 0, 0, 0
	delete(c.Scoring.MeasureWeights, "output")
	c.Scoring.Confidence.MinCoverage = .4
	n := score.Score([]model.Fight{fixture("dps", "dps")}, nil, nil, c)[0]
	// The fight keeps the unbuilt core in its denominator (50%); with the core
	// unmeasured all night, the night keeps that score and is unranked.
	if n.Fights[0].Coverage != 50 || n.Coverage != 50 || !n.Tenths.Present || n.Rank.Present || part(t, n, "output").NotBuilt || n.UnrankedReason != "core part not measured: output" {
		t.Fatal("unconfigured core was removed from coverage or ranking")
	}
}

func TestNotBuiltFortyPlayerNight(t *testing.T) {
	f := fixture("dps")
	f.Players = nil
	f.Roles = map[string]string{}
	f.Events = nil
	boss := mt.Creature("Training Colossus", 42)
	for i := 0; i < 40; i++ {
		p := mt.Player(fmt.Sprintf("P%d-Synthetic", i+1))
		role := "dps"
		if i < 4 {
			role = "tank"
		} else if i < 12 {
			role = "healer"
		}
		f.Players = append(f.Players, p)
		f.Roles[p.ID] = role
		f.Events = append(f.Events, mt.At(110000).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{TimeMs: 110000, Kind: model.CastSuccess, Src: p})
	}
	f.GroupSize = 40
	ns := score.Score([]model.Fight{f}, nil, nil, config(t))
	counts := map[string]int{}
	for _, n := range ns {
		if !n.Rank.Present {
			t.Fatalf("synthetic role %s is unranked at coverage=%d", n.Fights[0].Role, n.Coverage)
		}
		counts[n.Fights[0].Role]++
	}
	if len(ns) != 40 || counts["tank"] != 4 || counts["healer"] != 8 || counts["dps"] != 28 {
		t.Fatalf("counts=%v total=%d", counts, len(ns))
	}
}
