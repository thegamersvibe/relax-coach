package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// enchantWeightOnUsed is for tests that pin coverage edges with preparation as
// an unmeasured part, written when an absent enchants measure still counted
// in the denominator. It moves the enchants quarter onto "used", which no
// shipped card ticks, so it stays unmeasured and keeps its weight: the
// fixture's arithmetic, and so its edge, is the same as before.
func enchantWeightOnUsed(c cfg.Config) cfg.Config {
	c.Scoring.MeasureWeights["preparation"] = map[string]float64{"stock": 25, "bag_gear": 25, "used": 50}
	return c
}

// twins scores two otherwise identical players of one role in one fight, each
// with a readable addon report, and returns them in fixture order.
func twins(t *testing.T, c cfg.Config, f model.Fight) (model.NightScore, model.NightScore) {
	t.Helper()
	reports := []model.PrepReport{stock(f.Players[0]), stock(f.Players[1])}
	night := score.Score([]model.Fight{f}, nil, reports, c)
	if len(night) != 2 {
		t.Fatalf("scored %d players, want 2", len(night))
	}
	byID := map[string]model.NightScore{}
	for _, n := range night {
		byID[n.PlayerID] = n
	}
	return byID[f.Players[0].ID], byID[f.Players[1].ID]
}

// fullyMeasurable leaves no always-unavailable measure in the parts that are
// built (mechanics' avoidable is never measured), so a player whose every
// measure was read has full coverage.
func fullyMeasurable(c cfg.Config) cfg.Config {
	c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 100}
	return c
}

// sameCoverage requires the unmeasured player to keep the measured player's
// full preparation, fight and night coverage.
func sameCoverage(t *testing.T, measured, unmeasured model.NightScore) {
	t.Helper()
	if measured.Fights[0].Coverage != 100 || measured.Coverage != 100 {
		t.Fatalf("fixture: measured player coverage fight=%d night=%d, want 100", measured.Fights[0].Coverage, measured.Coverage)
	}
	pm, pu := part(t, measured, "preparation"), part(t, unmeasured, "preparation")
	if pm.Evidence.Counts["measured.enchants"] != 1 || pu.Evidence.Counts["measured.enchants"] != 0 {
		t.Fatalf("fixture: measured.enchants = %d and %d, want 1 and 0", pm.Evidence.Counts["measured.enchants"], pu.Evidence.Counts["measured.enchants"])
	}
	if pm.Coverage != 100 || pu.Coverage != 100 {
		t.Errorf("preparation coverage measured=%d unmeasured=%d, want 100 and 100", pm.Coverage, pu.Coverage)
	}
	if !pu.Tenths.Present || pu.Tenths.V != pm.Tenths.V {
		t.Errorf("preparation points measured=%v unmeasured=%v, want equal", pm.Tenths, pu.Tenths)
	}
	// Points may differ: the checked enchants are evidence the other player
	// lacks, so they carry weight in his score only. Coverage may not.
	if fm, fu := measured.Fights[0], unmeasured.Fights[0]; fu.Coverage != fm.Coverage || !fu.Tenths.Present {
		t.Errorf("fight coverage measured=%d unmeasured=%d (score %v), want equal", fm.Coverage, fu.Coverage, fu.Tenths)
	}
	if unmeasured.Coverage != measured.Coverage || !unmeasured.Tenths.Present {
		t.Errorf("night coverage measured=%d unmeasured=%d (score %v), want equal", measured.Coverage, unmeasured.Coverage, unmeasured.Tenths)
	}
}

// A player with no gear snapshot in the fight (every trash pull, or a boss
// pull the log wrote none for) keeps the coverage of a player whose enchants
// were checked and complete. "used" carries no weight here so that every other
// preparation measure is measured for both players.
func TestUnmeasuredEnchantsCostNoCoverage(t *testing.T) {
	c := fullyMeasurable(config(t))
	c.Scoring.MeasureWeights["preparation"] = map[string]float64{"stock": 25, "bag_gear": 25, "enchants": 50}
	f := fixture("dps", "dps")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID)}
	measured, unmeasured := twins(t, c, f)
	sameCoverage(t, measured, unmeasured)
}

// An unreadable enchant field is unmeasured too: with the shipped weights and a
// ticked card that both players meet, it costs no coverage.
func TestUnreadableEnchantsCostNoCoverage(t *testing.T) {
	c := fullyMeasurable(usedConfig(t, usedRules()))
	f := fixture("tank", "tank")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	unreadable := pull(b, "0", auraFlask)
	unreadable.Gear[4].Extra = []string{"(1,0)"}
	f.Combatants = []model.Combatant{pull(a, "0", auraFlask), unreadable}
	measured, unmeasured := twins(t, c, f)
	if got := part(t, unmeasured, "preparation").Evidence.Counts["measured.used"]; got != 1 {
		t.Fatalf("fixture: used must be measured beside the unreadable chest, got %d", got)
	}
	sameCoverage(t, measured, unmeasured)
}

// With the shipped rules and no snapshot at all, the enchants quarter leaves the
// preparation denominator: stock and bag gear are two of the three quarters
// left, and the fight denominator loses the same quarter of preparation's
// role weight (2.5 of 100 for a DPS).
func TestUnmeasuredEnchantsLeaveTheFightDenominator(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID)}
	withSnapshot, unmeasured := twins(t, c, f)
	// No snapshot: 50 of the 75 weight left, floored.
	if p := part(t, unmeasured, "preparation"); p.Coverage != 66 || !p.Tenths.Present || p.Tenths.V != 1000 {
		t.Fatalf("preparation = %v at %d, want 100.0 at 66", p.Tenths, p.Coverage)
	}
	// Measured enchants: 75 of 100, as before.
	if p := part(t, withSnapshot, "preparation"); p.Coverage != 75 {
		t.Fatalf("measured preparation coverage = %d, want 75", p.Coverage)
	}
	// Fight: output 35 + activity 25 + mechanics 20*0.7 + preparation 10*0.5
	// over 100 - 10 (utility not built) - 2.5 (enchants absent) = 79/87.5.
	if got := unmeasured.Fights[0].Coverage; got != 90 {
		t.Fatalf("fight coverage without a snapshot = %d, want 90 (79/87.5)", got)
	}
	// With the snapshot: (79 + 2.5) / 90.
	if got := withSnapshot.Fights[0].Coverage; got != 90 {
		t.Fatalf("fight coverage with a snapshot = %d, want 90 (81.5/90)", got)
	}
}

// Only the log's missing evidence is excluded. When the rules configure no
// missing_prep_item penalty the measure is unconfigured, and an unconfigured
// measure inside a built part keeps its weight, as before.
func TestUnconfiguredEnchantPenaltyKeepsItsWeight(t *testing.T) {
	c := config(t)
	delete(c.Scoring.CountPenalties, "missing_prep_item")
	f := fixture("dps", "dps")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID)}
	a, b := twins(t, c, f)
	for _, n := range []model.NightScore{a, b} {
		if p := part(t, n, "preparation"); p.Coverage != 50 || p.Evidence.Counts["measured.enchants"] != 0 {
			t.Fatalf("%s: preparation coverage %d measured.enchants %d, want 50 and 0", n.PlayerID, p.Coverage, p.Evidence.Counts["measured.enchants"])
		}
	}
}

// "used" reads the same snapshot as enchants. A player whose card ticks a
// requirement but who has no snapshot in the fight keeps the coverage of a
// player whose card was checked and met: both absent quarters leave the
// preparation denominator.
func TestUnmeasuredUsedCostsNoCoverage(t *testing.T) {
	c := fullyMeasurable(usedConfig(t, usedRules()))
	f := fixture("tank", "tank")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	f.Combatants = []model.Combatant{pull(a, "0", auraFlask)}
	measured, unmeasured := twins(t, c, f)
	pm, pu := part(t, measured, "preparation"), part(t, unmeasured, "preparation")
	if pm.Evidence.Counts["measured.used"] != 1 || pu.Evidence.Counts["measured.used"] != 0 {
		t.Fatalf("fixture: measured.used = %d and %d, want 1 and 0", pm.Evidence.Counts["measured.used"], pu.Evidence.Counts["measured.used"])
	}
	sameCoverage(t, measured, unmeasured)
}

// A snapshot with an empty aura list cannot show what the player used either:
// the ticked card stays unmeasured and costs no coverage, while the enchants
// read from the same snapshot still count.
func TestEmptyAuraListUsedCostsNoCoverage(t *testing.T) {
	c := fullyMeasurable(usedConfig(t, usedRules()))
	f := fixture("tank", "tank")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	f.Combatants = []model.Combatant{pull(a, "0", auraFlask), pull(b, "0")}
	measured, empty := twins(t, c, f)
	if measured.Fights[0].Coverage != 100 || measured.Coverage != 100 {
		t.Fatalf("fixture: measured player coverage fight=%d night=%d, want 100", measured.Fights[0].Coverage, measured.Coverage)
	}
	p := part(t, empty, "preparation")
	if p.Evidence.Counts["measured.used"] != 0 || p.Evidence.Counts["measured.enchants"] != 1 {
		t.Fatalf("fixture: measured.used=%d measured.enchants=%d, want 0 and 1", p.Evidence.Counts["measured.used"], p.Evidence.Counts["measured.enchants"])
	}
	if p.Coverage != 100 || empty.Fights[0].Coverage != 100 || empty.Coverage != 100 || !empty.Tenths.Present {
		t.Errorf("empty aura list: preparation=%d fight=%d night=%d (score %v), want 100, 100, 100", p.Coverage, empty.Fights[0].Coverage, empty.Coverage, empty.Tenths)
	}
}

// When enchants and "used" carry all of preparation's weight and the log has
// no snapshot of the player, the whole part leaves his fight denominator.
func TestOnlyAbsentPrepMeasuresLeaveThePart(t *testing.T) {
	c := fullyMeasurable(usedConfig(t, usedRules()))
	c.Scoring.MeasureWeights["preparation"] = map[string]float64{"used": 50, "enchants": 50}
	f := fixture("tank", "tank")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	f.Combatants = []model.Combatant{pull(a, "0", auraFlask)}
	measured, unmeasured := twins(t, c, f)
	if measured.Fights[0].Coverage != 100 || part(t, measured, "preparation").Coverage != 100 {
		t.Fatalf("fixture: measured player fight=%d preparation=%d, want 100 and 100", measured.Fights[0].Coverage, part(t, measured, "preparation").Coverage)
	}
	if p := part(t, unmeasured, "preparation"); p.Tenths.Present || p.Coverage != 0 {
		t.Fatalf("preparation = %v at %d, want unmeasured at 0", p.Tenths, p.Coverage)
	}
	if unmeasured.Fights[0].Coverage != 100 || unmeasured.Coverage != 100 || !unmeasured.Tenths.Present {
		t.Errorf("fight=%d night=%d (score %v), want 100 and 100", unmeasured.Fights[0].Coverage, unmeasured.Coverage, unmeasured.Tenths)
	}
}

// A card that ticks nothing leaves "used" unconfigured: with no snapshot it
// keeps its weight, and only the enchants quarter leaves (50 of 75).
func TestUntickedUsedKeepsItsWeight(t *testing.T) {
	c := usedConfig(t, usedRules())
	f := fixture("healer", "healer")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	x, y := twins(t, c, f)
	for _, n := range []model.NightScore{x, y} {
		if p := part(t, n, "preparation"); p.Coverage != 66 || p.Evidence.Counts["measured.used"] != 0 {
			t.Fatalf("%s: preparation coverage %d measured.used %d, want 66 and 0", n.PlayerID, p.Coverage, p.Evidence.Counts["measured.used"])
		}
	}
}

// A night that mixes a fight without a gear snapshot and one with it: each
// fight's points are what they were, but the night weights a fight by its
// coverage, so the fight that no longer loses coverage counts for more and
// the night score shifts. Under the old rule this night was 62.3 at 89%.
func TestMixedSnapshotNightShiftsThroughCoverageWeighting(t *testing.T) {
	c := config(t)
	bare, worn2 := fixture("dps", "dps"), fixture("dps", "dps")
	worn2.ID = "fight2"
	a := bare.Players[0].ID
	worn2.Combatants = []model.Combatant{worn(a)}
	for i := range worn2.Events {
		if worn2.Events[i].Src.ID == a && worn2.Events[i].Amount.Present {
			worn2.Events[i].Amount.V = 1500
		}
	}
	reports := []model.PrepReport{stock(bare.Players[0]), stock(bare.Players[1])}
	for _, n := range score.Score([]model.Fight{bare, worn2}, nil, reports, c) {
		if n.PlayerID != a {
			continue
		}
		if len(n.Fights) != 2 {
			t.Fatalf("fights = %d", len(n.Fights))
		}
		for i, want := range []struct {
			tenths   int64
			coverage int
		}{{772, 90}, {479, 90}} {
			fs := n.Fights[i]
			if fs.Tenths != model.Some(want.tenths) || fs.Coverage != want.coverage {
				t.Errorf("fight %d = %v at %d%%, want %d at %d%%", i+1, fs.Tenths, fs.Coverage, want.tenths, want.coverage)
			}
		}
		if n.Tenths != model.Some(625) || n.Coverage != 90 {
			t.Errorf("night = %v at %d%%, want 625 at 90%%", n.Tenths, n.Coverage)
		}
		return
	}
	t.Fatal("player not scored")
}

// The card that decides whether "used" is asked is the spec's own, as in the
// measure itself: an Arms tank's card ticks nothing although the tank card
// does, so his "used" keeps its weight (50 of 75); a Fury healer's card ticks
// a flask although the healer card does not, so his leaves (50 of 50).
func TestUsedRequiredReadsTheSpecCard(t *testing.T) {
	c := usedConfig(t, usedRules())
	for _, tc := range []struct {
		role, spec string
		coverage   int
	}{{"tank", "WARRIOR.arms", 66}, {"healer", "WARRIOR.fury", 100}} {
		f := fixture(tc.role, tc.role)
		a, b := f.Players[0].ID, f.Players[1].ID
		f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
		f.Specs = map[string]string{a: tc.spec, b: tc.spec}
		x, y := twins(t, c, f)
		for _, n := range []model.NightScore{x, y} {
			if p := part(t, n, "preparation"); p.Coverage != tc.coverage || p.Evidence.Counts["measured.used"] != 0 {
				t.Errorf("%s as %s: preparation coverage %d measured.used %d, want %d and 0", tc.spec, tc.role, p.Coverage, p.Evidence.Counts["measured.used"], tc.coverage)
			}
		}
	}
}

// Each absent measure takes its own weight out: with "used" at 30 and
// enchants at 20, a ticked card without a snapshot leaves stock and bag gear
// as 50 of 50.
func TestAbsentUsedTakesItsOwnWeight(t *testing.T) {
	c := usedConfig(t, usedRules())
	c.Scoring.MeasureWeights["preparation"] = map[string]float64{"stock": 25, "bag_gear": 25, "used": 30, "enchants": 20}
	f := fixture("tank", "tank")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	x, y := twins(t, c, f)
	for _, n := range []model.NightScore{x, y} {
		if p := part(t, n, "preparation"); p.Coverage != 100 || p.Evidence.Counts["measured.used"] != 0 || p.Evidence.Counts["measured.enchants"] != 0 {
			t.Errorf("%s: preparation coverage %d, counts %v, want 100 with used and enchants unmeasured", n.PlayerID, p.Coverage, p.Evidence.Counts)
		}
	}
}

// Rules that name no enchantable slot leave enchants unconfigured: there is
// nothing the log could have held, so the measure keeps its weight (stock and
// bag gear are 50 of 100) whether or not the player has a snapshot.
func TestNoEnchantableSlotKeepsTheEnchantsWeight(t *testing.T) {
	c := config(t)
	c.Enchants.EnchantableSlots = nil
	f := fixture("healer", "healer")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID)}
	x, y := twins(t, c, f)
	for _, n := range []model.NightScore{x, y} {
		if p := part(t, n, "preparation"); p.Coverage != 50 || p.Evidence.Counts["measured.enchants"] != 0 {
			t.Errorf("%s: preparation coverage %d measured.enchants %d, want 50 and 0", n.PlayerID, p.Coverage, p.Evidence.Counts["measured.enchants"])
		}
	}
}
