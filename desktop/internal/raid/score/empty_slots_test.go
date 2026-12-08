package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// emptied returns a readable snapshot with nothing worn at the given gear
// positions.
func emptied(c model.Combatant, positions ...int) model.Combatant {
	for _, p := range positions {
		c.Gear[p] = model.GearSlot{Extra: []string{"()", "()", "()"}}
	}
	return c
}

// A readable snapshot measures enchants even when the required slots are
// empty: each empty required slot is missing, exactly as an unenchanted item
// there, so wearing nothing never costs less coverage or fewer points than
// wearing the item unenchanted (review of #133, finding 1, first probe).
func TestEmptyRequiredSlotsCountAsMissingEnchants(t *testing.T) {
	c := config(t)
	f := fixture("tank", "tank")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Combatants = []model.Combatant{emptied(worn(a), enchantSlots...), worn(b, enchantSlots...)}
	empty, bare := twins(t, c, f)
	pe, pb := part(t, empty, "preparation"), part(t, bare, "preparation")
	if pe.Evidence.Counts["measured.enchants"] != 1 {
		t.Fatalf("empty required slots in a readable snapshot: measured.enchants = %d, want 1", pe.Evidence.Counts["measured.enchants"])
	}
	if got := pe.Evidence.Counts["enchant_slots_missing"]; got != int64(len(enchantSlots)) {
		t.Errorf("enchant_slots_missing = %d, want %d", got, len(enchantSlots))
	}
	if pe.Coverage != pb.Coverage || pe.Tenths != pb.Tenths {
		t.Errorf("preparation empty = %v at %d, unenchanted = %v at %d, want equal", pe.Tenths, pe.Coverage, pb.Tenths, pb.Coverage)
	}
	if fe, fb := empty.Fights[0], bare.Fights[0]; fe.Coverage != fb.Coverage || fe.Tenths != fb.Tenths {
		t.Errorf("fight empty = %v at %d, unenchanted = %v at %d, want equal", fe.Tenths, fe.Coverage, fb.Tenths, fb.Coverage)
	}
}

// One empty required slot beside enchanted ones costs one missing item.
func TestOneEmptyRequiredSlotIsOneMissingEnchant(t *testing.T) {
	f := fixture("tank")
	f.Combatants = []model.Combatant{emptied(worn(f.Players[0].ID), enchantSlots[0])}
	_, counts := enchantCounts(t, f, nil)
	if counts["measured.enchants"] != 1 || counts["enchant_slots_missing"] != 1 || counts["points_tenths.enchants"] != 750 {
		t.Errorf("one empty required slot: %v, want measured, 1 missing, 75.0", counts)
	}
}

// A weapon-buff-only card with an empty main hand and a readable aura list:
// "used" is measured and the weapon buff is missing, as for a worn main hand
// without one (review of #133, finding 1, second probe).
func TestEmptyMainHandMissesTheWeaponBuff(t *testing.T) {
	doc := usedRules()
	off := map[string]any{"required": false}
	doc["roles"].(map[string]any)["melee"] = map[string]any{"flask": off, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": map[string]any{"required": true}, "potionShown": false}
	c := usedConfig(t, doc)
	f := fixture("dps", "dps")
	a, b := f.Players[0].ID, f.Players[1].ID
	f.Classes = map[string]string{a: "WARRIOR", b: "WARRIOR"}
	f.Combatants = []model.Combatant{emptied(pull(a, "0", auraFood), 15), pull(b, "0", auraFood)}
	empty, unbuffed := twins(t, c, f)
	pe, pu := part(t, empty, "preparation"), part(t, unbuffed, "preparation")
	if pe.Evidence.Counts["measured.used"] != 1 || pe.Evidence.Counts["prep_missing.weapon_buff"] != 1 {
		t.Fatalf("empty main hand: measured.used = %d, prep_missing.weapon_buff = %d, want 1 and 1", pe.Evidence.Counts["measured.used"], pe.Evidence.Counts["prep_missing.weapon_buff"])
	}
	if pe.Evidence.Counts["points_tenths.used"] != pu.Evidence.Counts["points_tenths.used"] {
		t.Errorf("used points empty = %d, unbuffed = %d, want equal", pe.Evidence.Counts["points_tenths.used"], pu.Evidence.Counts["points_tenths.used"])
	}
	if pe.Coverage > pu.Coverage {
		t.Errorf("preparation coverage empty main hand = %d, unbuffed = %d: an empty slot may not cost less", pe.Coverage, pu.Coverage)
	}
}

// The loader accepts measure weights summing to 100 within 1e-9. With every
// preparation weight absent the part leaves the fight whatever the exact
// total, so coverage stays within 0..100 on both sides of the tolerance
// (review of #133, finding 2).
func TestAbsentPrepShareUsesTheActualWeightTotal(t *testing.T) {
	for name, enchants := range map[string]float64{"total above 100": 50.0000000005, "total below 100": 49.9999999995} {
		c := usedConfig(t, usedRules())
		c.Scoring.MeasureWeights["preparation"] = map[string]float64{"enchants": enchants, "used": 50}
		c.Scoring.Weights.DPS = cfg.PartWeights{Mechanics: 0.000000001, Preparation: 99.999999999}
		f := fixture("dps")
		f.Classes = map[string]string{f.Players[0].ID: "WARRIOR"}
		night := score.Score([]model.Fight{f}, nil, nil, c)
		if len(night) != 1 {
			t.Fatalf("%s: scored %d players", name, len(night))
		}
		n := night[0]
		if fc := n.Fights[0].Coverage; fc < 0 || fc > 100 || n.Coverage < 0 || n.Coverage > 100 {
			t.Errorf("%s: fight coverage %d, night coverage %d, want within 0..100", name, fc, n.Coverage)
		}
		if p := part(t, n, "preparation"); p.Coverage < 0 || p.Coverage > 100 {
			t.Errorf("%s: preparation coverage %d, want within 0..100", name, p.Coverage)
		}
	}
}
