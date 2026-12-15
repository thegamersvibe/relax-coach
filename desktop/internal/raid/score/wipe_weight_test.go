package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.8.0 (E3): with scoring.night.progress_rule "tonight" a boss wipe
// is a progress wipe unless the same encounter on the same difficulty was
// killed earlier in the night. Progress wipes weigh kill_weight; farm wipes
// weigh farm_wipe_weight and together at most farm_wipe_cap of the player's
// boss weight. "off" keeps the flat wipe_weight.

// at moves a fixture fight to start dt ms later and gives it an ID.
func at(f model.Fight, dt int64, id string, success int64) model.Fight {
	f.ID = id + "0000000000000000000000000000000000000000000000000000000000000000"[len(id):]
	f.StartMs += dt
	f.EndMs += dt
	f.Success = model.Some(success)
	events := append([]model.Event{}, f.Events...)
	for i := range events {
		events[i].TimeMs += dt
	}
	f.Events = events
	return f
}

func e3Kill(dt int64, id string) model.Fight {
	return at(fixture("dps", "dps", "dps", "dps", "dps"), dt, id, 1)
}

// e3Wipe is a wipe in which the first player deals a tenth of his kill
// damage, so his wipe row scores far below his kill row.
func e3Wipe(dt int64, id string) model.Fight {
	f := at(fixture("dps", "dps", "dps", "dps", "dps"), dt, id, 0)
	for i := range f.Events {
		if f.Events[i].Src.ID == f.Players[0].ID && f.Events[i].Kind == model.Damage {
			f.Events[i].Amount = model.Some(600)
		}
	}
	return f
}

func e3Night(t *testing.T, c cfg.Config, fights ...model.Fight) model.NightScore {
	t.Helper()
	n := score.NewNight(model.RunRaid, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	for _, ns := range n.Result() {
		if ns.PlayerID == fights[0].Players[0].ID {
			return ns
		}
	}
	t.Fatal("first player not scored")
	return model.NightScore{}
}

// e3Check compares the night score with the weighted mean of the player's
// fight rows under want (fight ID -> weight). Every row has the same parts
// measured, so coverage cancels out of the mean.
func e3Check(t *testing.T, ns model.NightScore, want map[string]*big.Rat) {
	t.Helper()
	num, den := new(big.Rat), new(big.Rat)
	tenths := map[string]int64{}
	for _, fs := range ns.Fights {
		w, ok := want[fs.FightID]
		if !ok || !fs.Tenths.Present {
			t.Fatalf("unexpected row %s %+v", fs.FightID[:2], fs.Tenths)
		}
		tenths[fs.FightID] = fs.Tenths.V
		num.Add(num, new(big.Rat).Mul(w, new(big.Rat).SetInt64(fs.Tenths.V)))
		den.Add(den, w)
	}
	if len(tenths) != len(want) {
		t.Fatalf("rows %d, want %d", len(tenths), len(want))
	}
	exp, _ := new(big.Rat).Quo(num, den).Float64()
	if !ns.Tenths.Present || float64(ns.Tenths.V) < exp-0.5001 || float64(ns.Tenths.V) > exp+0.5001 {
		t.Fatalf("night %v, want the weighted mean %.2f of rows %v", ns.Tenths, exp, tenths)
	}
}

func r(a, b int64) *big.Rat { return big.NewRat(a, b) }

func TestE3ShippedValues(t *testing.T) {
	n := config(t).Scoring.Night
	if n.ProgressRule != "tonight" || n.FarmWipeWeight != .25 || n.FarmWipeCap != .2 || n.WipeWeight != .5 {
		t.Fatalf("shipped night %+v", n)
	}
}

func TestE3ProgressWipeWeighsAKill(t *testing.T) {
	c := config(t)
	w, k := e3Wipe(0, "a"), e3Kill(200000, "b")
	ns := e3Night(t, c, w, k)
	if ns.Fights[0].Tenths.V > ns.Fights[1].Tenths.V-100 {
		t.Fatalf("fixture rows too close: %v %v", ns.Fights[0].Tenths, ns.Fights[1].Tenths)
	}
	e3Check(t, ns, map[string]*big.Rat{w.ID: r(1, 1), k.ID: r(1, 1)})
}

func TestE3FarmWipeWeighsAQuarter(t *testing.T) {
	c := config(t)
	k, w := e3Kill(0, "b"), e3Wipe(200000, "a")
	// One farm wipe is exactly 20 % of 1.25: at the cap, not scaled.
	e3Check(t, e3Night(t, c, k, w), map[string]*big.Rat{k.ID: r(1, 1), w.ID: r(1, 4)})
	// Under the cap (0.25 of 2.25 kills+wipe) the quarter is the weight
	// itself, not the cap: a farm wipe weighed as a kill would be capped to
	// 0.5 here instead.
	k1, k2, w2 := e3Kill(0, "b"), e3Kill(200000, "c"), e3Wipe(400000, "a")
	e3Check(t, e3Night(t, c, k1, k2, w2), map[string]*big.Rat{k1.ID: r(1, 1), k2.ID: r(1, 1), w2.ID: r(1, 4)})
}

func TestE3FarmWipesAreCappedTogether(t *testing.T) {
	c := config(t)
	k, w1, w2, w3 := e3Kill(0, "b"), e3Wipe(200000, "c"), e3Wipe(400000, "d"), e3Wipe(600000, "e")
	// 3 × 0.25 = 0.75 > 0.25 (20 % of the night): each scales to 1/12.
	e3Check(t, e3Night(t, c, k, w1, w2, w3), map[string]*big.Rat{k.ID: r(1, 1), w1.ID: r(1, 12), w2.ID: r(1, 12), w3.ID: r(1, 12)})
}

func TestE3OffKeepsTheFlatWipeWeight(t *testing.T) {
	c := config(t)
	c.Scoring.Night.ProgressRule = "off"
	w, k := e3Wipe(0, "a"), e3Kill(200000, "b")
	e3Check(t, e3Night(t, c, w, k), map[string]*big.Rat{w.ID: r(1, 2), k.ID: r(1, 1)})
	k2, w2 := e3Kill(0, "b"), e3Wipe(200000, "a")
	e3Check(t, e3Night(t, c, k2, w2), map[string]*big.Rat{w2.ID: r(1, 2), k2.ID: r(1, 1)})
}

// A kill on another difficulty does not make the wipe a farm wipe.
func TestE3ProgressIsPerDifficulty(t *testing.T) {
	c := config(t)
	k, w := e3Kill(0, "b"), e3Wipe(200000, "a")
	k.DifficultyID, w.DifficultyID = 3, 4
	e3Check(t, e3Night(t, c, k, w), map[string]*big.Rat{k.ID: r(1, 1), w.ID: r(1, 1)})
	w.DifficultyID = 3
	e3Check(t, e3Night(t, c, k, w), map[string]*big.Rat{k.ID: r(1, 1), w.ID: r(1, 4)})
}

// A player who was only in farm wipes keeps his score: the cap is relative
// to his other boss weight, and with none there is nothing to cap against.
func TestE3OnlyFarmWipesAreNotCappedToZero(t *testing.T) {
	c := config(t)
	k := at(fixture("dps", "dps", "dps", "dps", "dps"), 0, "b", 1)
	w := at(fixture("dps", "dps", "dps", "dps", "dps", "dps", "dps"), 200000, "a", 0)
	n := score.NewNight(model.RunRaid, []model.Fight{k, w}, nil, c)
	n.Fight(k, nil)
	n.Fight(w, nil)
	for _, ns := range n.Result() {
		if ns.PlayerID == w.Players[6].ID {
			if !ns.Tenths.Present || len(ns.Fights) != 1 || ns.Tenths != ns.Fights[0].Tenths {
				t.Fatalf("farm-only player %+v", ns)
			}
			return
		}
	}
	t.Fatal("farm-only player missing")
}

func TestE3FarmWipesListsOnlyWipesAfterAKill(t *testing.T) {
	c := config(t)
	w0, k, w1 := e3Wipe(0, "a"), e3Kill(200000, "b"), e3Wipe(400000, "c")
	got := score.FarmWipes(model.RunRaid, []model.Fight{w0, k, w1}, c)
	if len(got) != 1 || !got[w1.ID] {
		t.Fatalf("farm wipes %v", got)
	}
	c.Scoring.Night.ProgressRule = "off"
	if got := score.FarmWipes(model.RunRaid, []model.Fight{w0, k, w1}, c); len(got) != 0 {
		t.Fatalf("off: farm wipes %v", got)
	}
}

// The officer page's night-by-part table weighs fights as the score does.
func TestE3NightPartsFollowTheCap(t *testing.T) {
	c := config(t)
	k, w1, w2, w3 := e3Kill(0, "b"), e3Wipe(200000, "c"), e3Wipe(400000, "d"), e3Wipe(600000, "e")
	fights := []model.Fight{k, w1, w2, w3}
	ns := e3Night(t, c, fights...)
	sum, err := score.NightRoleParts(model.RunRaid, fights, ns, c)
	if err != nil {
		t.Fatal(err)
	}
	weights := map[string]*big.Rat{k.ID: r(1, 1), w1.ID: r(1, 12), w2.ID: r(1, 12), w3.ID: r(1, 12)}
	num, den := new(big.Rat), new(big.Rat)
	for _, fs := range ns.Fights {
		for _, p := range fs.Parts {
			if p.Name == "output" && p.Tenths.Present {
				num.Add(num, new(big.Rat).Mul(weights[fs.FightID], big.NewRat(p.Tenths.V, 10)))
				den.Add(den, weights[fs.FightID])
			}
		}
	}
	want := new(big.Rat).Quo(num, den)
	if got := sum.Parts["output"]; got == nil || got.Cmp(want) != 0 {
		t.Fatalf("output part %v, want %v", got, want)
	}
}
