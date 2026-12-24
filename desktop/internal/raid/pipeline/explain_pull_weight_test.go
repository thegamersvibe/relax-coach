package pipeline

import (
	"fmt"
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

// Trash carries the night's trash share (0.05) however many pulls it has, so
// ten trash deaths do not hide what the boss kill lost.
func TestCauseShareRespectsTheTrashShare(t *testing.T) {
	death := part("mechanics", 500, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 0, "measured.avoidable", 1, "points_tenths.avoidable", 1000))
	for _, scored := range []bool{true, false} {
		t.Run(fmt.Sprintf("scored=%v", scored), func(t *testing.T) {
			fights, rows := []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{waterRow()}
			for i := 0; i < 10; i++ {
				fights = append(fights, pullAt(fmt.Sprintf("trash%d", i), true, false, int64(i+1)*300000))
				rows = append(rows, death)
			}
			in := pullWeightInput(t, fights, rows)
			if !scored {
				in.Night.Tenths = model.Opt{} // no published score: the nominal estimate
			}
			// avoidable weighs 0.3 of Mechanics and deaths 0.5:
			// 0.95×0.3 / (0.95×0.3 + 0.05×0.5), not 0.3 / (0.3 + 10×0.5)
			if share, want := causeShare(in, "mechanics", "avoidable"), big.NewRat(57, 62); share == nil || share.Cmp(want) != 0 {
				t.Errorf("avoidable share %v, want %v", share, want)
			}
			if _, next := explainShown(in); len(next) == 0 || !strings.HasPrefix(next[0], "Move out of Boiling Water: 2 hits") {
				t.Errorf("next %q, want the Boiling Water advice first", next)
			}
		})
	}
}

// Causes rank by the points they cost: an aggro episode on each of four
// capped farm wipes costs less together than the hits on the kill.
func TestAdviceOrderFollowsFightWeights(t *testing.T) {
	aggro := part("mechanics", 500, counts("aggro_episodes", 1, "measured.avoidable", 1, "points_tenths.avoidable", 1000, "measured.boss_swings", 1, "points_tenths.boss_swings", 0))
	fights, rows := []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{waterRow()}
	for i := 0; i < 4; i++ {
		fights = append(fights, pullAt(fmt.Sprintf("wipe%d", i), false, true, int64(i+1)*300000))
		rows = append(rows, aggro)
	}
	_, next := explainShown(pullWeightInput(t, fights, rows))
	if len(next) != 2 || !strings.HasPrefix(next[0], "Move out of Boiling Water: 2 hits") || !strings.HasPrefix(next[1], "Stay off the boss's threat: 4 aggro episodes") {
		t.Errorf("next %q, want Boiling Water before the aggro episodes", next)
	}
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

// The carrier splash and the ability compare at their pulls' weights too, and
// the line still names every hit of the night.
func TestFarmWipeSplashDoesNotReplaceTheAbility(t *testing.T) {
	splash := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 0,
		"avoidable_spell_1328846_hits", 1, "avoidable_spell_1328846_damage", 500, "carrier_splash_hits", 2, "carrier_aura_1298627_hits", 2))
	fights, rows := []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{waterRow()}
	for wipes := 1; wipes <= 6; wipes++ {
		fights = append(fights, pullAt(fmt.Sprintf("wipe%d", wipes), false, true, int64(wipes)*300000))
		rows = append(rows, splash)
		want := fmt.Sprintf("Move out of Boiling Water: %d hits ", 2+wipes)
		if _, next := explainShown(pullWeightInput(t, fights, rows)); len(next) != 1 || !strings.HasPrefix(next[0], want) {
			t.Errorf("%d farm wipes: next %q, want %q", wipes, next, want)
		}
	}
}

// Ten trash pulls share the trash's part of the night, so their ability does
// not replace the boss kill's.
func TestTrashDamageDoesNotReplaceTheBossAbility(t *testing.T) {
	other := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 0,
		"avoidable_spell_900402_hits", 1, "avoidable_spell_900402_damage", 9000))
	fights, rows := []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{waterRow()}
	for i := 0; i < 10; i++ {
		fights = append(fights, pullAt(fmt.Sprintf("trash%d", i), true, false, int64(i+1)*300000))
		rows = append(rows, other)
	}
	if _, next := explainShown(pullWeightInput(t, fights, rows)); len(next) != 1 || !strings.HasPrefix(next[0], "Move out of Boiling Water: 2 hits ") {
		t.Errorf("next %q, want the boss kill's Boiling Water", next)
	}
}
