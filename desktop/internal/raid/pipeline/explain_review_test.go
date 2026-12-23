package pipeline

import (
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// مانع B1: summary and per-player counts use only the counted pulls. A boss
// wipe E4 left out of the scores (not engaged) adds no avoidable hit.
func TestReviewB1AvoidTallyWithoutDroppedPulls(t *testing.T) {
	counted := explainFight("k1", true)
	counted.EncounterID = 3337
	counted.Players = []model.Actor{{ID: "d"}}
	counted.Roles = map[string]string{"d": "dps"}
	counted.Events = []model.Event{dmg("d", 1250494, "Wild Slash", 3000, 0)}
	left := explainFight("w1", false)
	left.EncounterID = 3337
	left.Players = []model.Actor{{ID: "d"}}
	left.Roles = map[string]string{"d": "dps"}
	left.Events = []model.Event{dmg("d", 1250494, "Wild Slash", 5000, 0), dmg("d", 1250494, "Wild Slash", 5000, 0), dmg("d", 1250494, "Wild Slash", 0, 0)}
	var tally AvoidTally
	tally.Add(counted, testConfig(t))
	tally.Add(left, testConfig(t))
	got := tally.Without([]model.DroppedPull{{FightID: "w1"}})
	want := map[string]AvoidHits{"Wild Slash": {Hits: 1, Damage: 3000}}
	if !reflect.DeepEqual(got.Raid, want) || !reflect.DeepEqual(got.Player["d"], want) || got.Taken["d"] != 3000 {
		t.Fatalf("counted tally raid %+v player %+v taken %d", got.Raid, got.Player["d"], got.Taken["d"])
	}
}

// مانع B1: deaths in a left-out pull are not counted in any summary or
// player line.
func TestReviewB1CountedDeathsSkipDroppedPulls(t *testing.T) {
	deaths := []DeathView{{Player: "P1", KilledBy: "Wild Slash", fightID: "k1"}, {Player: "P1", KilledBy: "Wild Slash", fightID: "w1"}}
	got := countedDeaths(deaths, []model.DroppedPull{{FightID: "w1"}})
	if len(got) != 1 || got[0].fightID != "k1" {
		t.Fatalf("counted deaths %+v", got)
	}
}

// مانع B2: bag counts are per-fight snapshots of the same bag: the night
// value is the largest snapshot, never a sum over fights.
func TestReviewB2BagSnapshotsAreNotSummed(t *testing.T) {
	in := dpsInput(t)
	fs := in.Night.Fights[0]
	fs2 := fs
	fs2.FightID = "f2"
	in.Night.Fights = []model.FightScore{fs, fs2}
	for i := range in.Night.Fights {
		ps := append([]model.Part(nil), in.Night.Fights[i].Parts...)
		ps[4] = part("preparation", 1000, counts("potion_count", 3, "food_count", 2, "better_gear_slots", 1, "measured.stock", 1, "points_tenths.stock", 1000))
		in.Night.Fights[i].Parts = ps
	}
	e := gather(in, "preparation")
	if e.sum["potion_count"] != 3 || e.sum["food_count"] != 2 || e.sum["better_gear_slots"] != 1 {
		t.Fatalf("bag snapshot sums %+v", e.sum)
	}
}

// مانع S1: deaths charged to a player (a tank owns others' lost-boss deaths)
// are named apart from his own deaths, never "3 charged deaths of 1 death".
func TestReviewS1ChargedVersusOwnDeaths(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[2] = part("mechanics", 600, counts("owned_deaths", 3, "measured.deaths", 1, "points_tenths.deaths", 600, "measured.avoidable", 0))
	_, _, diag := explainPlayer(in)
	l := lineOf(diag, "Mechanics")
	if !strings.Contains(l, "3 deaths charged to you") || !strings.Contains(l, "your own deaths in counted boss pulls: 1") || strings.Contains(l, " of 1 death") {
		t.Fatalf("mechanics %q", l)
	}
}

// مانع S2: the points-lost basis counts only measured parts, as the engine
// does; an unmeasured part's weight does not dilute the loss.
func TestReviewS2LossBasisIsMeasuredPartsOnly(t *testing.T) {
	in := dpsInput(t)
	delete(in.Summary.Parts, "preparation")
	in.Night.Fights[0].Parts[4] = model.Part{Name: "preparation", Evidence: model.Evidence{Counts: counts("potion_count", 3)}}
	w := in.Config.Scoring.Weights.DPS
	// The applied loss (COMPILED D27): the published gap (100 − 60) split by
	// weight × missing points over the measured parts only (Output 0, Activity
	// 70, Mechanics 60); the unmeasured Preparation is not in the basis.
	total := new(big.Rat)
	for _, x := range []struct{ w, missing float64 }{{w.Output, 100}, {w.Activity, 30}, {w.Mechanics, 40}} {
		total.Add(total, new(big.Rat).SetFloat64(x.w*x.missing))
	}
	want := new(big.Rat).Mul(new(big.Rat).Quo(new(big.Rat).SetFloat64(w.Output*100), total), big.NewRat(40, 1)).FloatString(1)
	_, _, diag := explainPlayer(in)
	if l := lineOf(diag, "Output"); !strings.HasPrefix(l, "Output 0.0 (−"+want+"): ") {
		t.Fatalf("output %q, want loss %s", l, want)
	}
}
