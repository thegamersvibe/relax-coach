package pipeline

import (
	"math/big"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// pullWeightInput is a raid night of invented pulls that each lost points on
// Mechanics only; mechanics[i] is the row of fights[i].
func pullWeightInput(t *testing.T, fights []model.Fight, mechanics []model.Part) ExplainInput {
	in := dpsInput(t)
	full := in.Night.Fights[0]
	in.Fights, in.Night.Fights = map[string]model.Fight{}, nil
	for i, f := range fights {
		f.EncounterID = 3345
		in.Fights[f.ID] = f
		row := full
		row.FightID, row.Tenths = f.ID, model.Some(800)
		row.Parts = []model.Part{
			part("output", 1000, counts("measured.boss_damage", 1, "points_tenths.boss_damage", 1000)),
			part("activity", 1000, counts("measured.active_time", 1, "points_tenths.active_time", 1000)),
			mechanics[i],
		}
		in.Night.Fights = append(in.Night.Fights, row)
	}
	in.Night.Tenths = model.Some(800)
	in.Summary.Parts = map[string]*big.Rat{"output": rat(1000), "activity": rat(1000), "mechanics": rat(500)}
	in.Deaths = nil
	return in
}

func pullAt(id string, kill, boss bool, at int64) model.Fight {
	f := explainFight(id, kill)
	f.Boss, f.StartMs = boss, at
	return f
}

// waterRow lost its points to two Boiling Water hits.
func waterRow() model.Part {
	return part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000,
		"measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_spell_1328846_hits", 2, "avoidable_spell_1328846_damage", 1000))
}

// A pull the score weighs at 0 does not choose the ability the advice names.
func TestZeroWeightPullDoesNotPickTheAdvice(t *testing.T) {
	other := part("mechanics", 500, counts("measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_spell_900402_hits", 9, "avoidable_spell_900402_damage", 90000))
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0), pullAt("wipe", false, true, 300000)}, []model.Part{waterRow(), other})
	in.Config.Scoring.Night.FarmWipeWeight = 0
	if _, next := explainShown(in); len(next) != 1 || !strings.HasPrefix(next[0], "Move out of Boiling Water: 2 hits") {
		t.Errorf("next %q, want only the Boiling Water advice from the kill", next)
	}
}

// The kill lost its avoidable points to hits that did no damage (absorbed), so
// only the wipe has a damaging ability. A wipe of weight 0 still gives no
// advice; at its normal weight it does.
func TestZeroWeightPullGivesNoAdvice(t *testing.T) {
	absorbed := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000,
		"measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_spell_1328846_hits", 2, "avoidable_spell_1328846_damage", 0))
	other := part("mechanics", 500, counts("measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_spell_900402_hits", 9, "avoidable_spell_900402_damage", 90000))
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0), pullAt("wipe", false, true, 300000)}, []model.Part{absorbed, other})
	if _, next := explainShown(in); len(next) != 1 || !strings.HasPrefix(next[0], "Move out of spell 900402: 9 hits") {
		t.Errorf("wipe at its normal weight: next %q, want its ability", next)
	}
	in.Config.Scoring.Night.FarmWipeWeight = 0
	if _, next := explainShown(in); len(next) != 0 {
		t.Errorf("wipe at weight 0: next %q, want no advice", next)
	}
}

// Two encounters of the rules spell one ability differently: every reading of
// the night uses one name, the lowest encounter id's, with all its hits.
func TestOneSpellIDHasOneName(t *testing.T) {
	both := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 0,
		"avoidable_spell_1328846_hits", 2, "avoidable_spell_1328846_damage", 1000, "avoidable_spell_900402_hits", 1, "avoidable_spell_900402_damage", 100))
	in := pullWeightInput(t, []model.Fight{pullAt("one", true, true, 0), pullAt("two", true, true, 300000)}, []model.Part{both, both})
	in.Config = in.Config.Snapshot()
	in.Config.Encounters.Encounters = append(in.Config.Encounters.Encounters, cfg.EncounterRule{ID: 9999, Name: "Training", Source: "synthetic",
		Mechanics: []cfg.Mechanic{{ID: "synthetic-water", Spell: cfg.Spell{Name: "boiling water", ID: 1328846}, Avoidable: true}}})
	two := in.Fights["two"]
	two.EncounterID = 9999
	in.Fights["two"] = two
	for i := 0; i < 200; i++ { // map order differs from run to run
		if _, next := explainShown(in); len(next) != 1 || !strings.HasPrefix(next[0], "Move out of Boiling Water: 4 hits") {
			t.Fatalf("run %d: next %q, want Boiling Water with its 4 hits", i, next)
		}
		raid, _ := AdmittedRaidAvoidable([]model.NightScore{in.Night}, in.Fights, in.Config)
		if h := raid["Boiling Water"]; h != (AvoidHits{Hits: 4, Damage: 2000}) || len(raid) != 2 {
			t.Fatalf("run %d: raid list %v, want one Boiling Water row", i, raid)
		}
	}
}
