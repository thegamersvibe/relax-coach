package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// #187: the farm-wipe cap of a night whose core part was measured is taken
// over the boss fights that kept it. A boss kill that dropped out for a
// missing core part adds no weight to cap against: the score and the
// contributing weights are those of the night without it.
func TestFarmCapIsOverTheCoreMeasuredBosses(t *testing.T) {
	c := config(t)
	k, w1, w2, w3 := e3Kill(0, "b"), e3Wipe(200000, "c"), e3Wipe(400000, "d"), e3Wipe(600000, "e")
	// A boss kill in which every player only casts: activity is measured,
	// output (the dps core part) is not, so it drops out of the score.
	dropped := e3Kill(100000, "z")
	dropped.Events = nil
	for _, p := range dropped.Players {
		dropped.Events = append(dropped.Events, model.Event{TimeMs: dropped.StartMs + 10000, Kind: model.CastSuccess, Src: p})
	}
	without := e3Night(t, c, k, w1, w2, w3)
	fights := []model.Fight{k, dropped, w1, w2, w3}
	with := e3Night(t, c, fights...)
	if fs := with.Fights[1]; fs.FightID != dropped.ID || fs.UnrankedReason != model.CorePartReason("output") || !fs.Tenths.Present {
		t.Fatalf("fixture kill is not a measured core-less fight: %s %q %v", fs.FightID[:1], fs.UnrankedReason, fs.Tenths)
	}
	if with.Tenths != without.Tenths || !with.Tenths.Present {
		t.Fatalf("night with a dropped boss kill %v, without %v", with.Tenths, without.Tenths)
	}
	weights, capped := score.NightContributing(model.RunRaid, fights, with, "dps", c)
	want := map[string]*big.Rat{k.ID: r(1, 1), w1.ID: r(1, 12), w2.ID: r(1, 12), w3.ID: r(1, 12)}
	if !capped || len(weights) != len(want) {
		t.Fatalf("contributing %d fights (want %d), capped %v", len(weights), len(want), capped)
	}
	for id, w := range want {
		if weights[id] == nil || weights[id].Cmp(w) != 0 {
			t.Fatalf("contributing %s weight %v, want %v", id[:1], weights[id], w)
		}
	}
}

// A farm wipe under the cap keeps farm_wipe_weight and the cap is not
// reported; a fight with no score (nothing measured) is not a contributing
// fight even though the score keeps its weight at zero coverage.
func TestNightContributingUncappedAndUnscored(t *testing.T) {
	c := config(t)
	k, w := e3Kill(0, "b"), e3Wipe(200000, "c")
	fights := []model.Fight{k, w}
	ns := e3Night(t, c, fights...)
	weights, capped := score.NightContributing(model.RunRaid, fights, ns, "dps", c)
	if capped || len(weights) != 2 || weights[k.ID].Cmp(r(1, 1)) != 0 || weights[w.ID].Cmp(r(1, 4)) != 0 {
		t.Fatalf("kill + one farm wipe: %v capped %v, want 1 and 1/4 uncapped", weights, capped)
	}
	// The wipe row as a fight that measured nothing: no score, no part.
	blank := ns
	blank.Fights = append([]model.FightScore(nil), ns.Fights...)
	for i := range blank.Fights {
		if blank.Fights[i].FightID == w.ID {
			blank.Fights[i].Tenths = model.Opt{}
			blank.Fights[i].Parts = nil
		}
	}
	weights, _ = score.NightContributing(model.RunRaid, fights, blank, "dps", c)
	if _, ok := weights[w.ID]; ok || len(weights) != 1 {
		t.Fatalf("an unscored fight contributes: %v", weights)
	}
}
