package score_test

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// enchantSlots are the gear-list positions of the six slots the seed requires.
var enchantSlots = []int{14, 4, 8, 9, 7, 15}

// worn is a 19-entry snapshot with every item enchanted, minus the given
// positions, which hold an item without one.
func worn(playerID string, bare ...int) model.Combatant {
	c := model.Combatant{PlayerID: playerID}
	for i := 0; i < 19; i++ {
		c.Gear = append(c.Gear, model.GearSlot{ItemID: int64(900001 + i), ItemLevel: 60, Extra: []string{"(1900,0,0)", "()", "()"}})
	}
	for _, p := range bare {
		c.Gear[p].Extra = []string{"()", "()", "()"}
	}
	return c
}

func enchantCounts(t *testing.T, f model.Fight, reports []model.PrepReport) (model.Part, map[string]int64) {
	t.Helper()
	p := part(t, score.Score([]model.Fight{f}, nil, reports, config(t))[0], "preparation")
	return p, p.Evidence.Counts
}

func TestEnchantsMeasureCostsOnePrepItemPerMissingSlot(t *testing.T) {
	for missing, want := range map[int]int64{0: 1000, 1: 750, 2: 500, 3: 250, 4: 0, 5: 0, 6: 0} {
		f := fixture("tank")
		f.Combatants = []model.Combatant{worn(f.Players[0].ID, enchantSlots[:missing]...)}
		p, counts := enchantCounts(t, f, nil)
		if counts["measured.enchants"] != 1 || counts["points_tenths.enchants"] != want {
			t.Errorf("%d missing: measured=%d points=%d, want %d", missing, counts["measured.enchants"], counts["points_tenths.enchants"], want)
		}
		if counts["enchant_slots_checked"] != 6 || counts["enchant_slots_missing"] != int64(missing) {
			t.Errorf("%d missing: checked=%d missing=%d", missing, counts["enchant_slots_checked"], counts["enchant_slots_missing"])
		}
		// With no addon report the enchants are the only measured quarter.
		if !p.Tenths.Present || p.Tenths.V != want || p.Coverage != 25 {
			t.Errorf("%d missing: part=%v coverage=%d, want %d at 25", missing, p.Tenths, p.Coverage, want)
		}
	}
}

func TestEnchantsWithoutASnapshotAreUnmeasuredNotZero(t *testing.T) {
	for name, combatants := range map[string][]model.Combatant{
		"no snapshot":                nil,
		"another player's snapshot":  {worn("Player-1-0000FFFF", 4, 8)},
		"unknown list length":        {{PlayerID: "self", Gear: worn("", 0).Gear[:18]}},
		"unreadable enchant field":   {func() model.Combatant { c := worn("self"); c.Gear[4].Extra = []string{"(1,0)"}; return c }()},
		"no gear kept":               {{PlayerID: "self"}},
		"third value set, bare":      {func() model.Combatant { c := worn("self"); c.Gear[4].Extra = []string{"(0,0,1)"}; return c }()},
		"third value set, enchanted": {func() model.Combatant { c := worn("self"); c.Gear[4].Extra = []string{"(1900,0,1)"}; return c }()},
		"minus zero":                 {func() model.Combatant { c := worn("self"); c.Gear[4].Extra = []string{"(-0,0,0)"}; return c }()},
		"id too long":                {func() model.Combatant { c := worn("self"); c.Gear[4].Extra = []string{"(0,1000000,0)"}; return c }()},
	} {
		f := fixture("tank")
		for i := range combatants {
			if combatants[i].PlayerID == "self" {
				combatants[i].PlayerID = f.Players[0].ID
			}
		}
		f.Combatants = combatants
		p, counts := enchantCounts(t, f, nil)
		if counts["measured.enchants"] != 0 || p.Tenths.Present || p.Coverage != 0 {
			t.Errorf("%s: measured=%d part=%v coverage=%d", name, counts["measured.enchants"], p.Tenths, p.Coverage)
		}
		if _, ok := counts["points_tenths.enchants"]; ok {
			t.Errorf("%s: points written for an unmeasured check", name)
		}
		if _, ok := counts["enchant_slots_missing"]; ok {
			t.Errorf("%s: a missing count written for an unmeasured check", name)
		}
	}
}

func TestEnchantsUseThePlayersFirstSnapshotOfTheFight(t *testing.T) {
	f := fixture("tank", "dps")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Combatants = []model.Combatant{worn(b, 4, 8, 14), worn(a, 15), worn(a), worn(b)}
	night := score.Score([]model.Fight{f}, nil, nil, config(t))
	got := map[string]int64{}
	for _, n := range night {
		got[n.PlayerID] = part(t, n, "preparation").Evidence.Counts["enchant_slots_missing"]
	}
	if got[a] != 1 || got[b] != 3 {
		t.Fatalf("missing by player = %v, want %s:1 %s:3", got, a, b)
	}
}

func TestEnchantsShareThePreparationPartWithTheAddonReport(t *testing.T) {
	f := fixture("tank")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID, 4, 8)}
	p, counts := enchantCounts(t, f, []model.PrepReport{stock(f.Players[0])})
	// stock 100, bag gear 100, enchants 50, each a quarter; "used" is not measured.
	if counts["points_tenths.stock"] != 1000 || counts["points_tenths.bag_gear"] != 1000 || counts["points_tenths.enchants"] != 500 {
		t.Fatalf("counts=%v", counts)
	}
	if p.Coverage != 75 || !p.Tenths.Present || p.Tenths.V != 833 {
		t.Fatalf("part=%v coverage=%d, want 83.3 at 75", p.Tenths, p.Coverage)
	}
}

func TestEnchantPenaltyComesFromTheRulesFile(t *testing.T) {
	c := config(t)
	f := fixture("tank")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID, 4, 8)}
	c.Scoring.CountPenalties["missing_prep_item"] = 10
	if got := part(t, score.Score([]model.Fight{f}, nil, nil, c)[0], "preparation").Evidence.Counts["points_tenths.enchants"]; got != 800 {
		t.Fatalf("penalty 10: points=%d, want 800", got)
	}
	delete(c.Scoring.CountPenalties, "missing_prep_item")
	if got := part(t, score.Score([]model.Fight{f}, nil, nil, c)[0], "preparation").Evidence.Counts; got["measured.enchants"] != 0 {
		t.Fatalf("no penalty configured must leave the check unmeasured: %v", got)
	}
	c = config(t)
	c.Enchants.EnchantableSlots = []string{"main_hand"}
	if got := part(t, score.Score([]model.Fight{f}, nil, nil, c)[0], "preparation").Evidence.Counts; got["enchant_slots_checked"] != 1 || got["points_tenths.enchants"] != 1000 {
		t.Fatalf("one configured slot: %v", got)
	}
}

// The site's night-file reader is strict about keys but takes any integer
// count, so the missing slots travel as one count per slot name.
func TestEnchantsNameEachMissingSlotInTheCounts(t *testing.T) {
	f := fixture("tank")
	f.Combatants = []model.Combatant{worn(f.Players[0].ID, 4, 14)}
	_, counts := enchantCounts(t, f, nil)
	named := map[string]int64{}
	for k, v := range counts {
		if strings.HasPrefix(k, "enchant_missing.") {
			named[k] = v
		}
	}
	if len(named) != 2 || named["enchant_missing.chest"] != 1 || named["enchant_missing.back"] != 1 {
		t.Fatalf("named missing slots = %v", named)
	}
	f.Combatants = []model.Combatant{worn(f.Players[0].ID)}
	_, counts = enchantCounts(t, f, nil)
	for k := range counts {
		if strings.HasPrefix(k, "enchant_missing.") {
			t.Fatalf("a slot named missing on fully enchanted gear: %s", k)
		}
	}
}
