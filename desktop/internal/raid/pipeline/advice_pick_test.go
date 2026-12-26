package pipeline

// Which fix "Next raid: fix this" names once the scorer has priced the
// mistakes. The prices are stated; the rows are invented.
import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func pickRow(kv ...any) model.Part {
	return part("mechanics", 500, counts(append([]any{"measured.avoidable", 1, "points_tenths.avoidable", 500}, kv...)...))
}

func TestAdvicePicksByCostThenDamageHitsAndSpellID(t *testing.T) {
	const a, b = water, stranger // a "Boiling Water", b "spell 900402"; b < a
	row := func(aHits, aDamage, bHits, bDamage, splash int) model.Part {
		return pickRow(spellHits(a), aHits, spellDamage(a), aDamage, spellHits(b), bHits, spellDamage(b), bDamage, "carrier_splash_hits", splash)
	}
	for _, x := range []struct {
		name string
		row  model.Part
		p    prices
		want []string
	}{
		{"cost before damage and hits", row(1, 10, 9, 90000, 0), prices{spell: map[int64]int64{a: 21, b: 20}}, []string{"Move out of Boiling Water: 1 hit (−2.1 points)"}},
		{"equal cost: damage before hits", row(1, 20, 9, 10, 0), prices{spell: map[int64]int64{a: 20, b: 20}}, []string{"Move out of Boiling Water: 1 hit (−2.0 points)"}},
		{"equal cost and damage: hits", row(2, 20, 1, 20, 0), prices{spell: map[int64]int64{a: 20, b: 20}}, []string{"Move out of Boiling Water: 2 hits (−2.0 points)"}},
		{"all equal: the lowest spell id", row(2, 20, 2, 20, 0), prices{spell: map[int64]int64{a: 20, b: 20}}, []string{"Move out of spell 900402: 2 hits (−2.0 points)"}},
		{"splash costs more than the ability", row(3, 9000, 0, 0, 1), prices{spell: map[int64]int64{a: 20}, splash: 21}, []string{"Keep carrier splash off the raid: 1 carrier splash hit (−2.1 points)"}},
		{"ability costs more than the splash", row(1, 10, 0, 0, 9), prices{spell: map[int64]int64{a: 21}, splash: 20}, []string{"Move out of Boiling Water: 1 hit (−2.1 points)"}},
		{"exactly one point is worth a line", row(1, 10, 0, 0, 0), prices{spell: map[int64]int64{a: 10}}, []string{"Move out of Boiling Water: 1 hit (−1.0 points)"}},
		{"under one point is not", row(1, 10, 0, 0, 0), prices{spell: map[int64]int64{a: 9}}, nil},
		{"neither alone, both together", row(1, 10, 1, 20, 0), prices{spell: map[int64]int64{a: 6, b: 5}}, []string{"Avoid all of these: Boiling Water, spell 900402 (−1.1 points)"}},
		{"the group leaves out who is not needed", row(1, 10, 1, 20, 1), prices{spell: map[int64]int64{a: 4, b: 5}, splash: 9}, []string{"Avoid all of these: carrier splash, spell 900402 (−1.4 points)"}},
		{"not even together", row(1, 10, 1, 20, 0), prices{spell: map[int64]int64{a: 4, b: 5}}, nil},
		{"a charged splash is named under one point", row(1, 10, 0, 0, 2), prices{spell: map[int64]int64{a: 4}, splash: 3}, []string{"Keep carrier splash off the raid: 2 carrier splash hits (−0.3 points)"}},
		{"a splash that cost nothing is not", row(0, 0, 0, 0, 2), prices{}, nil},
		{"an ability without damage never drives", row(9, 0, 0, 0, 0), prices{spell: map[int64]int64{a: 40}}, nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{x.row})
			in.Cost = x.p.cost
			if _, next := explainShown(in); !slices.Equal(next, x.want) {
				t.Errorf("next %q, want %q", next, x.want)
			}
		})
	}
}

// At an equal cost and damage the hits decide, but only those on pulls that
// lost avoidable points: Boiling Water's six other hits cost nothing.
func TestAdviceTieIgnoresHitsOnLosslessPulls(t *testing.T) {
	lost := pickRow(spellHits(water), 2, spellDamage(water), 500, spellHits(stranger), 3, spellDamage(stranger), 500)
	lossless := part("mechanics", 1000, counts("measured.avoidable", 1, "points_tenths.avoidable", 1000, spellHits(water), 6, spellDamage(water), 10))
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0), pullAt("other", true, true, 300000)}, []model.Part{lost, lossless})
	in.Cost = prices{spell: map[int64]int64{water: 20, stranger: 20}}.cost
	want := []string{"Move out of spell 900402: 3 hits (−2.0 points)"}
	if _, next := explainShown(in); !slices.Equal(next, want) {
		t.Errorf("next %q, want %q", next, want)
	}
}

// Three causes where only the first and the last together reach a point: the
// line names those two, not the one between them.
func TestAdviceGroupIsTheSmallestInOrder(t *testing.T) {
	const c int64 = 900403
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{pickRow(
		spellHits(water), 1, spellDamage(water), 300, spellHits(stranger), 1, spellDamage(stranger), 200, spellHits(c), 1, spellDamage(c), 100)})
	in.Cost = func(m score.Mistake) model.Opt {
		if slices.Contains(m.Spells, water) && slices.Contains(m.Spells, c) {
			return model.Some(30)
		}
		return model.Some(0)
	}
	want := []string{"Avoid all of these: Boiling Water, spell 900403 (−3.0 points)"}
	if _, next := explainShown(in); !slices.Equal(next, want) {
		t.Errorf("next %q, want %q", next, want)
	}
}

// The one-point floor holds for the other fixes too.
func TestAdviceLeavesOutFixesUnderAPoint(t *testing.T) {
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0)}, []model.Part{part("mechanics", 1000, counts("measured.avoidable", 1, "points_tenths.avoidable", 1000))})
	in.Night.Fights[0].Parts = append(in.Night.Fights[0].Parts, part("preparation", 500, counts("measured.enchants", 1, "points_tenths.enchants", 500, "enchant_missing.back", 1)))
	in.Summary.Parts["preparation"] = rat(500)
	in.Cost = prices{prep: 9}.cost
	if _, next := explainShown(in); len(next) != 0 {
		t.Errorf("next %q, want none under a point", next)
	}
	in.Cost = prices{prep: 10}.cost
	if _, next := explainShown(in); !slices.Equal(next, []string{"Prepare: enchant back (−1.0 points)"}) {
		t.Errorf("next %q, want the Prepare line at one point", next)
	}
}

// The bags are shown at their fullest, but potions or food missing on one
// pull stay missing, whichever pull it was.
func TestBagShortageOnOnePullStays(t *testing.T) {
	for _, x := range []struct{ first, second, want int64 }{{3, 12, 12}, {12, 3, 12}, {0, 12, 0}, {12, 0, 0}} {
		in := pullWeightInput(t, []model.Fight{pullAt("one", true, true, 0), pullAt("two", true, true, 300000)}, []model.Part{
			part("preparation", 500, counts("potion_count", int(x.first), "food_count", int(x.first), "better_gear_slots", 0)),
			part("preparation", 500, counts("potion_count", int(x.second), "food_count", int(x.second), "better_gear_slots", 2))})
		if got := gather(in, "preparation").sum; got["potion_count"] != x.want || got["food_count"] != x.want || got["better_gear_slots"] != 2 {
			t.Errorf("%d then %d: potions %d, food %d, better items %d, want %d, %d, 2", x.first, x.second, got["potion_count"], got["food_count"], got["better_gear_slots"], x.want, x.want)
		}
	}
}

// Without a scorer there is no fix line: nothing falls back to the parts.
func TestAdviceWithoutAScorerNamesNothing(t *testing.T) {
	in := dpsInput(t)
	in.Cost = nil
	if _, next := explainShown(in); len(next) != 0 {
		t.Errorf("next %q, want none", next)
	}
}

// Two encounters spell one id differently. The pull with the lower encounter
// id weighs 0, so it does not rename the ability: the advice is the same with
// and without it (plan case 7).
func TestWeightlessPullDoesNotRenameTheAdvice(t *testing.T) {
	clean := part("mechanics", 1000, counts("measured.avoidable", 1, "points_tenths.avoidable", 1000))
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0), pullAt("trash", true, false, 300000)}, []model.Part{waterRow(), clean})
	in.Config = in.Config.Snapshot()
	in.Config.Scoring.Night.TrashShare = 0
	in.Config.Encounters.Encounters = append(in.Config.Encounters.Encounters, cfg.EncounterRule{ID: 9999, Name: "Training", Source: "synthetic",
		Mechanics: []cfg.Mechanic{{ID: "synthetic-water", Spell: cfg.Spell{Name: "Hot Water", ID: water}, Avoidable: true}}})
	kill := in.Fights["kill"]
	kill.EncounterID = 9999
	in.Fights["kill"] = kill
	want := []string{"Move out of Hot Water: 2 hits (−4.0 points)"}
	_, with := explainShown(in)
	in.Night.Fights = in.Night.Fights[:1]
	delete(in.Fights, "trash")
	_, without := explainShown(in)
	if !slices.Equal(with, want) || !slices.Equal(without, want) {
		t.Errorf("with the weightless pull %q, without it %q, want %q", with, without, want)
	}
}

// An item missing only on a pull of weight 0 is no advice, alone or next to
// one missing on the kill (plan case 8).
func TestWeightlessPullGivesNoPrepareLine(t *testing.T) {
	clean := func() model.Part { // preparation is the only thing left to advise
		return part("mechanics", 1000, counts("measured.avoidable", 1, "points_tenths.avoidable", 1000))
	}
	in := pullWeightInput(t, []model.Fight{pullAt("kill", true, true, 0), pullAt("wipe", false, true, 300000)}, []model.Part{clean(), clean()})
	prep := func(i int, tenths int64, kv ...any) {
		in.Night.Fights[i].Parts = append(in.Night.Fights[i].Parts, part("preparation", tenths, counts(kv...)))
	}
	prep(0, 1000, "measured.enchants", 1, "points_tenths.enchants", 1000)
	prep(1, 500, "measured.enchants", 1, "points_tenths.enchants", 500, "enchant_missing.back", 1)
	in.Summary.Parts["preparation"] = rat(900)
	if _, next := explainShown(in); !hasPrefix(next, "Prepare: enchant back") {
		t.Fatalf("control, a wipe that weighs: next %q, want the Prepare line", next)
	}
	in.Config.Scoring.Night.FarmWipeWeight = 0
	if _, next := explainShown(in); hasPrefix(next, "Prepare") {
		t.Errorf("next %q, want no Prepare line", next)
	}
	// The kill misses another enchant: the line names that one alone.
	in.Night.Fights[0].Parts[len(in.Night.Fights[0].Parts)-1] = part("preparation", 500, counts("measured.enchants", 1, "points_tenths.enchants", 500, "enchant_missing.feet", 1))
	in.Summary.Parts["preparation"] = rat(500)
	if _, next := explainShown(in); !hasPrefix(next, "Prepare: enchant feet (") {
		t.Errorf("next %q, want the kill's missing enchant alone", next)
	}
}
