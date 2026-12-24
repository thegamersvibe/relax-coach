package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// At least N of the listed groups: each group short of N is one missing item,
// never more than N; an elixir in two listed groups meets both.
func TestUsedElixirGroupsAtLeast(t *testing.T) {
	doc := usedRules()
	off := map[string]any{"required": false}
	doc["roles"].(map[string]any)["tank"] = map[string]any{"flask": off, "elixir": off, "elixirGroups": []any{"agility", "crit"},
		"elixirGroupsRequired": 1, "food": off, "weaponBuff": off, "potionShown": false}
	doc["roles"].(map[string]any)["healer"] = map[string]any{"flask": off, "elixir": off, "elixirGroups": []any{"agility", "crit"},
		"elixirGroupsRequired": 2, "food": off, "weaponBuff": off, "potionShown": false}
	c := usedConfig(t, doc)
	for _, tc := range []struct {
		name, role        string
		auras             []int64
		required, missing int64
		missingKey        string
	}{
		{"1 of 2, one group", "tank", []int64{auraAgility}, 1, 0, ""},
		{"1 of 2, none", "tank", []int64{auraFood}, 1, 1, "elixir_groups.1"},
		{"2 of 2, one group", "healer", []int64{auraAgility}, 2, 1, "elixir_groups.2"},
		{"2 of 2, a two-group elixir", "healer", []int64{auraTwoGroup}, 2, 0, ""},
		{"2 of 2, none", "healer", []int64{auraFood}, 2, 2, "elixir_groups.1"},
		{"2 of 2, a retired elixir does not count", "healer", []int64{auraAgility, auraRetired}, 2, 1, "elixir_groups.2"},
	} {
		f := usedFight(tc.role, func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", tc.auras...)} })
		counts := usedCounts(t, c, f)
		if counts["measured.used"] != 1 || counts["prep_items_required"] != tc.required || counts["prep_items_missing"] != tc.missing {
			t.Errorf("%s: %v", tc.name, counts)
		}
		if tc.missingKey != "" && counts["prep_missing."+tc.missingKey] != 1 {
			t.Errorf("%s: no %s in %v", tc.name, tc.missingKey, counts)
		}
		if want := 1000 - 250*tc.missing; counts["points_tenths.used"] != want {
			t.Errorf("%s: points %d, want %d", tc.name, counts["points_tenths.used"], want)
		}
	}
}

// Owner ruling: "any flask" also accepts a catalogue flask that has no aura id
// (it cannot be seen in a log). A player with no flask aura may be on it, so
// the flask requirement is left out for him (unmeasured), never charged.
func TestUsedAnyFlaskWithAnUnprovableFlask(t *testing.T) {
	t.Parallel()
	doc := usedRules()
	doc["catalogue"] = append(doc["catalogue"].([]any), map[string]any{"itemId": 9109, "name": "Synthetic Stone Flask", "category": "flask"})
	c := usedConfig(t, doc)
	// The tank card asks for any flask only: no flask aura leaves it unmeasured.
	f := usedFight("tank", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFood)} })
	requireUnmeasured(t, "any flask, none seen", usedCounts(t, c, f))
	// A seen flask still meets it.
	f = usedFight("tank", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFlaskB)} })
	if counts := usedCounts(t, c, f); counts["measured.used"] != 1 || counts["prep_items_required"] != 1 || counts["prep_items_missing"] != 0 {
		t.Fatalf("any flask, seen: %v", counts)
	}
	// Beside other requirements, only the flask drops out.
	f = usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraTwoGroup, auraFood)} })
	if counts := usedCounts(t, c, f); counts["measured.used"] != 1 || counts["prep_items_required"] != 4 || counts["prep_items_missing"] != 0 || counts["points_tenths.used"] != 1000 {
		t.Fatalf("melee card without a seen flask: %v", counts)
	}
	// A listed flask (the spec card's only list) is still charged: every
	// listed flask has an aura id.
	f = usedFight("dps", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFood)} })
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
	if counts := usedCounts(t, c, f); counts["measured.used"] != 1 || counts["prep_missing.flask"] != 1 {
		t.Fatalf("listed flask, none seen: %v", counts)
	}
	// A retired flask without an aura id never counts, so it proves nothing.
	doc = usedRules()
	doc["catalogue"] = append(doc["catalogue"].([]any), map[string]any{"itemId": 9109, "name": "Synthetic Stone Flask", "category": "flask", "retired": true})
	c = usedConfig(t, doc)
	f = usedFight("tank", func(id string) []model.Combatant { return []model.Combatant{pull(id, "7101", auraFood)} })
	if counts := usedCounts(t, c, f); counts["measured.used"] != 1 || counts["prep_missing.flask"] != 1 {
		t.Fatalf("retired unprovable flask: %v", counts)
	}
}
