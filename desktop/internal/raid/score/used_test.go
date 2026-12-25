package score_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Invented catalogue and cards: no id, name or card here is game data.
const (
	auraFlask, auraFlaskB, auraTwoGroup, auraAgility, auraRetired, auraFood = 8101, 8102, 8103, 8104, 8105, 8106
	tempStone, tempRetired, tempImbue                                       = 7101, 7102, 7199
)

func usedRules() map[string]any {
	off := map[string]any{"required": false}
	on := map[string]any{"required": true}
	none := map[string]any{"flask": off, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": off, "potionShown": false}
	melee := map[string]any{"flask": on, "elixir": off, "elixirGroups": []any{"agility", "crit"}, "food": on, "weaponBuff": on, "potionShown": true}
	tank := map[string]any{"flask": on, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": off, "potionShown": false}
	return map[string]any{
		"schema": 1, "version": "1.0.0", "source": "synthetic",
		"groups": []any{map[string]any{"id": "agility", "name": "Synthetic agility"}, map[string]any{"id": "crit", "name": "Synthetic crit"}},
		"catalogue": []any{
			map[string]any{"itemId": 9101, "name": "Synthetic Flask", "category": "flask", "auraIds": []any{auraFlask}},
			map[string]any{"itemId": 9102, "name": "Synthetic Other Flask", "category": "flask", "auraIds": []any{auraFlaskB}},
			map[string]any{"itemId": 9103, "name": "Synthetic Two-Stat Elixir", "category": "elixir", "auraIds": []any{auraTwoGroup}, "groups": []any{"agility", "crit"}},
			map[string]any{"itemId": 9104, "name": "Synthetic Agility Elixir", "category": "elixir", "auraIds": []any{auraAgility}, "groups": []any{"agility"}},
			map[string]any{"itemId": 9105, "name": "Synthetic Old Crit Elixir", "category": "elixir", "auraIds": []any{auraRetired}, "groups": []any{"crit"}, "retired": true},
			map[string]any{"itemId": 9106, "name": "Synthetic Food", "category": "food", "auraIds": []any{auraFood}},
			map[string]any{"itemId": 9107, "name": "Synthetic Stone", "category": "weapon", "tempEnchantIds": []any{tempStone}},
			map[string]any{"itemId": 9108, "name": "Synthetic Old Oil", "category": "weapon", "tempEnchantIds": []any{tempRetired}, "retired": true},
		},
		"dpsCards": map[string]any{"WARRIOR": "melee"},
		"roles":    map[string]any{"melee": melee, "ranged": none, "caster": none, "healer": none, "tank": tank},
		"specs": map[string]any{
			"WARRIOR.fury":       map[string]any{"flask": map[string]any{"required": true, "only": []any{9102}}, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": off, "potionShown": false},
			"WARRIOR.arms":       none,
			"ROGUE.combat":       map[string]any{"flask": off, "elixir": map[string]any{"required": true, "only": []any{9104}}, "elixirGroups": []any{}, "food": off, "weaponBuff": off, "potionShown": false},
			"PALADIN.holy":       map[string]any{"flask": off, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": map[string]any{"required": true, "only": []any{9107}}, "potionShown": false},
			"WARRIOR.protection": melee,
		},
	}
}

// usedConfig is the shipped rules with prep-rules.json replaced.
func usedConfig(t *testing.T, doc map[string]any) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files["prep-rules.json"] = &fstest.MapFile{Data: b}
	c, err := loadRules(t, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// pull is a warrior's snapshot with the given auras and main-hand temporary enchant.
func pull(playerID string, temp string, auras ...int64) model.Combatant {
	c := worn(playerID)
	c.Gear[15].Extra = []string{"(1900," + temp + ",0)", "()", "()"}
	for _, id := range auras {
		c.Auras = append(c.Auras, model.Aura{CasterID: playerID, SpellID: id, Stacks: 0})
	}
	return c
}

func usedFight(role string, snapshot func(id string) []model.Combatant) model.Fight {
	f := fixture(role)
	id := f.Players[0].ID
	f.Classes = map[string]string{id: "WARRIOR"}
	if snapshot != nil {
		f.Combatants = snapshot(id)
	}
	return f
}

func usedCounts(t *testing.T, c cfg.Config, f model.Fight) map[string]int64 {
	t.Helper()
	return part(t, score.Score([]model.Fight{f}, nil, nil, c)[0], "preparation").Evidence.Counts
}

func requireUnmeasured(t *testing.T, name string, counts map[string]int64) {
	t.Helper()
	if counts["measured.used"] != 0 {
		t.Errorf("%s: measured, points=%d", name, counts["points_tenths.used"])
	}
	for _, key := range []string{"points_tenths.used", "prep_items_required", "prep_items_met", "prep_items_missing"} {
		if _, ok := counts[key]; ok {
			t.Errorf("%s: %s written for an unmeasured check", name, key)
		}
	}
}

func TestUsedEveryRequirementMet(t *testing.T) {
	c := usedConfig(t, usedRules())
	f := usedFight("dps", func(id string) []model.Combatant {
		return []model.Combatant{pull(id, "7101", auraFlask, auraTwoGroup, auraFood)}
	})
	counts := usedCounts(t, c, f)
	if counts["measured.used"] != 1 || counts["points_tenths.used"] != 1000 {
		t.Fatalf("all met: %v", counts)
	}
	if counts["prep_items_required"] != 5 || counts["prep_items_met"] != 5 || counts["prep_items_missing"] != 0 {
		t.Fatalf("all met counts: %v", counts)
	}
}

func TestUsedEachRequirementMissingAlone(t *testing.T) {
	c := usedConfig(t, usedRules())
	for missing, snapshot := range map[string]func(id string) model.Combatant{
		"flask":             func(id string) model.Combatant { return pull(id, "7101", auraTwoGroup, auraFood) },
		"elixir_group.crit": func(id string) model.Combatant { return pull(id, "7101", auraFlask, auraAgility, auraFood) },
		"elixir_group.agility": func(id string) model.Combatant {
			c := pull(id, "7101", auraFlask, auraFood)
			c.Auras = append(c.Auras, model.Aura{SpellID: auraRetired}) // retired crit only: crit is missing too
			return c
		},
		"food":        func(id string) model.Combatant { return pull(id, "7101", auraFlask, auraTwoGroup) },
		"weapon_buff": func(id string) model.Combatant { return pull(id, "0", auraFlask, auraTwoGroup, auraFood) },
	} {
		f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{snapshot(id)} })
		counts := usedCounts(t, c, f)
		want, wantMissing := int64(750), int64(1)
		if missing == "elixir_group.agility" {
			want, wantMissing = 500, 2 // agility missing, and the retired elixir does not cover crit
		}
		if counts["measured.used"] != 1 || counts["points_tenths.used"] != want || counts["prep_items_missing"] != wantMissing || counts["prep_missing."+missing] != 1 {
			t.Errorf("%s missing: %v", missing, counts)
		}
		if counts["prep_items_required"] != 5 || counts["prep_items_met"] != 5-wantMissing {
			t.Errorf("%s missing: required/met %v", missing, counts)
		}
	}
}

func TestUsedFloorsAtZero(t *testing.T) {
	c := usedConfig(t, usedRules())
	f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "0", 1)} })
	counts := usedCounts(t, c, f)
	if counts["measured.used"] != 1 || counts["points_tenths.used"] != 0 || counts["prep_items_missing"] != 5 {
		t.Fatalf("nothing met: %v", counts)
	}
}

func TestUsedTwoGroupElixirSatisfiesBothGroups(t *testing.T) {
	c := usedConfig(t, usedRules())
	f := usedFight("dps", func(id string) []model.Combatant {
		return []model.Combatant{pull(id, "7101", auraFlask, auraTwoGroup, auraFood)}
	})
	counts := usedCounts(t, c, f)
	if counts["prep_missing.elixir_group.agility"] != 0 || counts["prep_missing.elixir_group.crit"] != 0 || counts["points_tenths.used"] != 1000 {
		t.Fatalf("two-group elixir: %v", counts)
	}
	// A one-group elixir covers only its own group.
	f = usedFight("dps", func(id string) []model.Combatant {
		return []model.Combatant{pull(id, "7101", auraFlask, auraAgility, auraFood)}
	})
	if counts := usedCounts(t, c, f); counts["prep_missing.elixir_group.crit"] != 1 || counts["prep_missing.elixir_group.agility"] != 0 {
		t.Fatalf("one-group elixir: %v", counts)
	}
}

func TestUsedSpecCardBeatsRoleCard(t *testing.T) {
	c := usedConfig(t, usedRules())
	for _, tc := range []struct {
		spec, role string
		auras      []int64
		points     int64
		required   int64
	}{
		{"WARRIOR.fury", "dps", []int64{auraFlask, auraTwoGroup, auraFood}, 750, 1}, // only the other flask counts
		{"WARRIOR.fury", "tank", []int64{auraFlaskB}, 1000, 1},                      // whatever the fight role
		{"ROGUE.combat", "dps", []int64{auraTwoGroup}, 750, 1},                      // only the listed elixir
		{"ROGUE.combat", "dps", []int64{auraAgility}, 1000, 1},
		{"", "tank", []int64{auraFlask}, 1000, 1}, // no spec: the role's card
	} {
		f := usedFight(tc.role, func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", tc.auras...)} })
		if tc.spec != "" {
			f.Specs = map[string]string{f.Players[0].ID: tc.spec}
		}
		counts := usedCounts(t, c, f)
		if counts["measured.used"] != 1 || counts["points_tenths.used"] != tc.points || counts["prep_items_required"] != tc.required {
			t.Errorf("%s as %s: %v", tc.spec, tc.role, counts)
		}
	}
	// A spec card that ticks nothing wins over a ticked role card: unmeasured.
	f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFlask)} })
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.arms"}
	requireUnmeasured(t, "spec card with nothing ticked", usedCounts(t, c, f))
}

func TestUsedUnmeasuredCases(t *testing.T) {
	c := usedConfig(t, usedRules())
	for name, f := range map[string]model.Fight{
		"no snapshot": usedFight("dps", nil),
		"another player's snapshot": usedFight("dps", func(string) []model.Combatant {
			return []model.Combatant{pull("Player-1-0000FFFF", "7101", auraFlask, auraTwoGroup, auraFood)}
		}),
		"empty aura list": func() model.Fight {
			f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101")} })
			// Mid-fight evidence does not rescue an empty list.
			f.Events = append(f.Events, model.Event{TimeMs: 120000, Kind: model.AuraApplied, Src: f.Players[0], Dst: f.Players[0], SpellID: auraFlask, AuraType: "BUFF"})
			return f
		}(),
		"card with nothing ticked": usedFight("healer", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFlask)} }),
		"dps with no card for the class": func() model.Fight {
			f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFlask)} })
			f.Classes = map[string]string{f.Players[0].ID: "DRUID"}
			return f
		}(),
		"dps with no class or spec": func() model.Fight {
			f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFlask)} })
			f.Classes = nil
			return f
		}(),
		"only an unreadable weapon requirement": func() model.Fight {
			f := usedFight("dps", func(id string) []model.Combatant {
				p := pull(id, "7101", auraFlask)
				p.Gear[15].Extra = []string{"(1900,7101)"}
				return []model.Combatant{p}
			})
			f.Specs = map[string]string{f.Players[0].ID: "PALADIN.holy"}
			return f
		}(),
	} {
		requireUnmeasured(t, name, usedCounts(t, c, f))
	}
	// No missing_prep_item penalty in the rules: unmeasured as well.
	rules := usedConfig(t, usedRules())
	delete(rules.Scoring.CountPenalties, "missing_prep_item")
	f := usedFight("dps", func(id string) []model.Combatant {
		return []model.Combatant{pull(id, "7101", auraFlask, auraTwoGroup, auraFood)}
	})
	requireUnmeasured(t, "no penalty configured", usedCounts(t, rules, f))
}

func TestUsedCountsAurasAppliedDuringTheFight(t *testing.T) {
	c := usedConfig(t, usedRules())
	f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraTwoGroup)} })
	me := f.Players[0]
	other := model.Actor{ID: "Player-1-0000FFFF", Name: "Hale-PvP-EU"}
	f.Events = append(f.Events,
		model.Event{TimeMs: 120000, Kind: model.AuraApplied, Src: me, Dst: me, SpellID: auraFlask, AuraType: "BUFF"},
		model.Event{TimeMs: 120000, Kind: model.AuraApplied, Src: me, Dst: other, SpellID: auraFood, AuraType: "BUFF"}, // on someone else
		model.Event{TimeMs: 120000, Kind: model.CastSuccess, Src: me, Dst: me, SpellID: auraFood},                      // a cast is not an aura
	)
	counts := usedCounts(t, c, f)
	if counts["prep_missing.flask"] != 0 || counts["prep_missing.food"] != 1 || counts["points_tenths.used"] != 750 {
		t.Fatalf("mid-fight application: %v", counts)
	}
}

// The fight keeps a short tail of events after its end. An aura counts when it
// was applied from the fight's start to its end, both included; one applied
// before the start or in the tail does not.
func TestUsedCountsOnlyAurasAppliedInsideTheFight(t *testing.T) {
	c := usedConfig(t, usedRules())
	for name, tc := range map[string]struct {
		at          func(f model.Fight) int64
		wantMissing int64
	}{
		"at the start":         {func(f model.Fight) int64 { return f.StartMs }, 0},
		"at the end":           {func(f model.Fight) int64 { return f.EndMs }, 0},
		"one ms after the end": {func(f model.Fight) int64 { return f.EndMs + 1 }, 1},
		"one ms before start":  {func(f model.Fight) int64 { return f.StartMs - 1 }, 1},
	} {
		f := usedFight("tank", func(id string) []model.Combatant { return []model.Combatant{pull(id, "0", auraFood)} })
		if f.EndMs <= f.StartMs {
			t.Fatalf("fixture fight has no length: %d..%d", f.StartMs, f.EndMs)
		}
		me := f.Players[0]
		f.Events = append(f.Events, model.Event{TimeMs: tc.at(f), Kind: model.AuraApplied, Src: me, Dst: me, SpellID: auraFlask, AuraType: "BUFF"})
		counts := usedCounts(t, c, f)
		if counts["prep_items_required"] != 1 || counts["prep_missing.flask"] != tc.wantMissing || counts["points_tenths.used"] != 1000-250*tc.wantMissing {
			t.Errorf("%s: %v", name, counts)
		}
	}
}

func TestUsedRetiredItemsDoNotCount(t *testing.T) {
	c := usedConfig(t, usedRules())
	for temp, wantMissing := range map[string]bool{"7101": false, "7102": true, "7199": false, "0": true} {
		// 7199 is no catalogue item (a class imbue or poison): with no list it counts.
		f := usedFight("dps", func(id string) []model.Combatant {
			return []model.Combatant{pull(id, temp, auraFlask, auraTwoGroup, auraFood)}
		})
		if got := usedCounts(t, c, f)["prep_missing.weapon_buff"] == 1; got != wantMissing {
			t.Errorf("temporary enchant %s: missing=%v, want %v", temp, got, wantMissing)
		}
	}
	// With a list, only the listed items' enchants count.
	for temp, wantMissing := range map[string]bool{"7101": false, "7199": true} {
		f := usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, temp, auraFlask)} })
		f.Specs = map[string]string{f.Players[0].ID: "PALADIN.holy"}
		if got := usedCounts(t, c, f)["prep_missing.weapon_buff"] == 1; got != wantMissing {
			t.Errorf("listed weapon buff, enchant %s: missing=%v, want %v", temp, got, wantMissing)
		}
	}
	// A retired id stops counting the moment the item is retired.
	doc := usedRules()
	doc["catalogue"].([]any)[0].(map[string]any)["retired"] = true
	f := usedFight("tank", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFlask)} })
	if counts := usedCounts(t, usedConfig(t, doc), f); counts["prep_missing.flask"] != 1 || counts["points_tenths.used"] != 750 {
		t.Fatalf("retired flask: %v", counts)
	}
}

func TestUsedWeaponBuffNeedsAReadableWornMainHand(t *testing.T) {
	c := usedConfig(t, usedRules())
	for name, edit := range map[string]func(*model.Combatant){
		"unreadable main hand": func(p *model.Combatant) { p.Gear[15].Extra = []string{"(1900,7101)"} },
		"unknown gear layout":  func(p *model.Combatant) { p.Gear = p.Gear[:18] },
	} {
		f := usedFight("dps", func(id string) []model.Combatant {
			p := pull(id, "7101", auraFlask, auraTwoGroup, auraFood)
			edit(&p)
			return []model.Combatant{p}
		})
		counts := usedCounts(t, c, f)
		if counts["prep_items_required"] != 4 || counts["points_tenths.used"] != 1000 {
			t.Errorf("%s: %v", name, counts)
		}
	}
	// A readable snapshot with an empty main hand: the weapon buff is
	// required and missing, as for a worn main hand without one.
	f := usedFight("dps", func(id string) []model.Combatant {
		p := pull(id, "7101", auraFlask, auraTwoGroup, auraFood)
		p.Gear[15] = model.GearSlot{Extra: []string{"()", "()", "()"}}
		return []model.Combatant{p}
	})
	if counts := usedCounts(t, c, f); counts["prep_items_required"] != 5 || counts["prep_missing.weapon_buff"] != 1 || counts["points_tenths.used"] != 750 {
		t.Errorf("empty main hand: %v", counts)
	}
}

// The shipped rules tick nothing, so the measure is unmeasured for any role.
func TestUsedShippedRulesLeaveItUnmeasured(t *testing.T) {
	for _, role := range []string{"dps", "healer", "tank"} {
		f := usedFight(role, func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", 1, 2, 3)} })
		requireUnmeasured(t, role, usedCounts(t, config(t), f))
	}
}

func TestUsedRequirementOrder(t *testing.T) {
	c := usedConfig(t, usedRules())
	card, _ := c.PrepCardFor("", "WARRIOR", "dps")
	check := c.CheckPrep(card, pull("p", "0", 1), nil)
	if !reflect.DeepEqual(check.Required, []string{"flask", "elixir_group.agility", "elixir_group.crit", "food", "weapon_buff"}) {
		t.Fatalf("order %v", check.Required)
	}
}
