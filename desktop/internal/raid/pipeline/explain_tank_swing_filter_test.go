package pipeline

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The Why swing facts read the same boss melee as the scored W3 measures
// (score/tank_survival.go bossMelee): swings from a boss unit or an
// encounter melee unit (Fight.MeleeUnits), with the swings on his corpse
// (cfg.CorpseHits) left out. So "Avoided X of Y boss swings" counts the
// swings boss_avoided is scored on. Synthetic units only.

var swingClaw = modeltest.Creature("Synthetic Claw", 271308) // 3489's melee unit

// meleeUnitInput is one 3489 tank pull whose melee unit is listed.
func meleeUnitInput(t *testing.T, events []model.Event) ExplainInput {
	t.Helper()
	in := swingInput(t, "tank", "tank", map[string][]swing{"f1": nil})
	f := in.Fights["f1"]
	f.EncounterID, f.Name = 3489, "Synthetic Spinner"
	f.MeleeUnits = []string{swingClaw.ID}
	f.Events = events
	in.Fights["f1"] = f
	return in
}

// A listed melee unit's swings are boss swings, avoided or landed; an add
// listed nowhere still is not.
func TestTankSwingWhyMeleeUnitSwingsCount(t *testing.T) {
	events := swingEvents(concat(
		repeat(2, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}),
		repeat(2, swing{src: swingBoss, dst: swingTank, amount: 100}),
		repeat(3, swing{src: swingClaw, dst: swingTank, miss: "PARRY"}),
		[]swing{{src: swingClaw, dst: swingTank, amount: 100, crushing: true}},
		repeat(2, swing{src: swingClaw, dst: swingTank, amount: 100}),
		repeat(4, swing{src: swingAdd, dst: swingTank, amount: 999, crit: true}),
	))
	why, _ := ExplainPlayer(meleeUnitInput(t, events))
	want := []string{
		"Avoided 5 of 10 boss swings (50.0%): dodge 2, parry 3",
		"0 crits and 1 crushing blow from 5 boss hits",
		"Boss hits averaged 100 damage before absorbs and blocks",
	}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("why = %q\nwant %q", got, want)
	}
}

// A boss swing on his corpse, landed or missed, before the resurrection
// that ends it, is no swing. The lethal hit and a swing after the revival
// are.
func TestTankSwingWhyCorpseSwingsDropped(t *testing.T) {
	events := swingEvents(concat(
		repeat(2, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}),
		repeat(2, swing{src: swingBoss, dst: swingTank, amount: 100}), // the second is the lethal hit
	))
	died := modeltest.At(3000).Dst(swingTank).Died(0).Build()
	corpse := swingEvents([]swing{{src: swingBoss, dst: swingTank, amount: 100, crushing: true}, {src: swingBoss, dst: swingTank, miss: "DODGE"}})
	for i := range corpse {
		corpse[i].TimeMs = 3001 + int64(i)
	}
	rez := model.Event{TimeMs: 4000, Kind: model.Resurrect, Dst: swingTank}
	after := swingEvents([]swing{{src: swingBoss, dst: swingTank, miss: "PARRY"}})
	after[0].TimeMs = 4001
	events = append(append(append(append(events, died), corpse...), rez), after...)
	why, _ := ExplainPlayer(meleeUnitInput(t, events))
	want := []string{
		"Avoided 3 of 5 boss swings (60.0%): dodge 2, parry 1",
		"0 crits and 0 crushing blows from 2 boss hits",
		"Boss hits averaged 100 damage before absorbs and blocks",
	}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("why = %q\nwant %q", got, want)
	}
}
