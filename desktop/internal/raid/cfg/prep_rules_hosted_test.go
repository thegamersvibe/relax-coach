package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The card form the officers' document uses for elixirs: at least N of the
// listed groups. Absent, every listed group is required (the earlier form).
func TestPrepRulesElixirGroupsAtLeast(t *testing.T) {
	t.Parallel()
	melee := func(d map[string]any) map[string]any { return d["roles"].(map[string]any)["melee"].(map[string]any) }
	doc := syntheticPrep()
	melee(doc)["elixirGroups"] = []any{"agility", "family"} // family has no elixir: listed, never meetable
	melee(doc)["elixirGroupsRequired"] = 1
	c := load(t, writePrep(t, doc))
	card, ok := c.PrepCardFor("", "WARRIOR", "dps")
	if !ok || card.ElixirGroupsRequired == nil || *card.ElixirGroupsRequired != 1 {
		t.Fatalf("card %+v", card)
	}
	// The count is the caller's own copy, like the lists.
	*card.ElixirGroupsRequired = 2
	if again, _ := c.PrepCardFor("", "WARRIOR", "dps"); *again.ElixirGroupsRequired != 1 {
		t.Fatal("the lookup shares its group count")
	}
	// Zero of the listed groups requires nothing.
	doc = syntheticPrep()
	only := map[string]any{"flask": map[string]any{"required": false}, "elixir": map[string]any{"required": false}, "elixirGroups": []any{"agility", "crit"},
		"elixirGroupsRequired": 0, "food": map[string]any{"required": false}, "weaponBuff": map[string]any{"required": false}, "potionShown": false}
	doc["roles"].(map[string]any)["tank"] = only
	c = load(t, writePrep(t, doc))
	if card, _ := c.PrepCardFor("", "", "tank"); card.Ticked() {
		t.Fatal("0 of the listed groups is ticked")
	}
	for name, tc := range map[string]struct {
		groups []any
		n      int
	}{
		"negative":                  {[]any{"agility", "crit"}, -1},
		"more than listed":          {[]any{"agility", "crit"}, 3},
		"more than a pull can meet": {[]any{"agility", "family"}, 2},
		"some with nothing listed":  {[]any{}, 1},
	} {
		doc := syntheticPrep()
		melee(doc)["elixirGroups"] = tc.groups
		melee(doc)["elixirGroupsRequired"] = tc.n
		if _, err := cfg.Load(writePrep(t, doc)); err == nil || !strings.Contains(err.Error(), "elixirGroups") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// A required list may name a retired item beside one a pull can show (the
// retired one never counts); a list with nothing a pull can show is refused.
func TestPrepRulesRequiredListWithARetiredItem(t *testing.T) {
	retired := map[string]any{"itemId": 9009, "name": "Synthetic Old Flask", "category": "flask", "auraIds": []any{8009}, "retired": true}
	doc := syntheticPrep()
	doc["catalogue"] = append(doc["catalogue"].([]any), retired)
	doc["specs"].(map[string]any)["WARRIOR.fury"].(map[string]any)["flask"] = map[string]any{"required": true, "only": []any{9001, 9009}}
	if _, err := cfg.Load(writePrep(t, doc)); err != nil {
		t.Fatalf("a list with one meetable flask refused: %v", err)
	}
	doc["specs"].(map[string]any)["WARRIOR.fury"].(map[string]any)["flask"] = map[string]any{"required": true, "only": []any{9009}}
	if _, err := cfg.Load(writePrep(t, doc)); err == nil || !strings.Contains(err.Error(), "flask.only") {
		t.Fatalf("a list of retired flasks only: err = %v", err)
	}
}

// Item names follow the site's rule: at most 256 UTF-16 units (a non-BMP
// character is two), and never blank.
func TestPrepRulesItemNameLength(t *testing.T) {
	name := func(units int) string { return strings.Repeat("x", units-2) + "\U0001F600" }
	doc := syntheticPrep()
	doc["catalogue"].([]any)[1].(map[string]any)["name"] = name(256)
	if _, err := cfg.Load(writePrep(t, doc)); err != nil {
		t.Fatalf("256 units refused: %v", err)
	}
	doc["catalogue"].([]any)[1].(map[string]any)["name"] = name(257)
	if _, err := cfg.Load(writePrep(t, doc)); err == nil || !strings.Contains(err.Error(), "catalogue[1].name") {
		t.Fatalf("257 units: err = %v", err)
	}
}

// Each item's aura-id and temporary-enchant-id list holds at most
// PrepMaxIDsPerItem ids: four times the longest list in the shipped file.
func TestPrepRulesIDListsPerItemAreBounded(t *testing.T) {
	ids := func(base, n int) []any {
		out := []any{}
		for i := range n {
			out = append(out, base+i)
		}
		return out
	}
	for _, key := range []string{"auraIds", "tempEnchantIds"} {
		at := 1
		if key == "tempEnchantIds" {
			at = 3
		}
		doc := syntheticPrep()
		doc["catalogue"].([]any)[at].(map[string]any)[key] = ids(7700, cfg.PrepMaxIDsPerItem)
		if _, err := cfg.Load(writePrep(t, doc)); err != nil {
			t.Fatalf("%s at the limit refused: %v", key, err)
		}
		doc["catalogue"].([]any)[at].(map[string]any)[key] = ids(7700, cfg.PrepMaxIDsPerItem+1)
		if _, err := cfg.Load(writePrep(t, doc)); err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("%s over the limit: err = %v", key, err)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "rules", "raid", "prep-rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shipped struct{ Catalogue []cfg.PrepItem }
	if err := json.Unmarshal(b, &shipped); err != nil {
		t.Fatal(err)
	}
	longest := 0
	for _, it := range shipped.Catalogue {
		longest = max(longest, len(it.AuraIDs), len(it.TempEnchantIDs))
	}
	if longest == 0 || cfg.PrepMaxIDsPerItem != 4*longest {
		t.Fatalf("PrepMaxIDsPerItem %d, want 4 x the shipped longest list %d", cfg.PrepMaxIDsPerItem, longest)
	}
}

// CheckPrep on "N of these groups" and on a flask nobody can see.
func TestPrepCheckAtLeastAndUnprovableFlask(t *testing.T) {
	melee := func(d map[string]any) map[string]any { return d["roles"].(map[string]any)["melee"].(map[string]any) }
	doc := syntheticPrep()
	doc["catalogue"] = append(doc["catalogue"].([]any),
		map[string]any{"itemId": 9010, "name": "Synthetic Crit Elixir", "category": "elixir", "auraIds": []any{8010}, "groups": []any{"crit"}},
		map[string]any{"itemId": 9011, "name": "Synthetic Stone Flask", "category": "flask"})
	melee(doc)["elixirGroupsRequired"] = 2
	melee(doc)["weaponBuff"] = map[string]any{"required": false}
	c := load(t, writePrep(t, doc))
	card, _ := c.PrepCardFor("", "WARRIOR", "dps")
	snapshot := func(auras ...int64) model.Combatant {
		var s model.Combatant
		for _, id := range auras {
			s.Auras = append(s.Auras, model.Aura{SpellID: id})
		}
		return s
	}
	for name, tc := range map[string]struct {
		auras             []int64
		required, missing []string
	}{
		// Flask unseen with an unprovable flask in the catalogue: left out.
		"crit only":            {[]int64{8010, 8003}, []string{"elixir_groups.1", "elixir_groups.2", "food"}, []string{"elixir_groups.2"}},
		"two-group elixir":     {[]int64{8002, 8003}, []string{"elixir_groups.1", "elixir_groups.2", "food"}, nil},
		"no elixir, no food":   {[]int64{8006}, []string{"elixir_groups.1", "elixir_groups.2", "food"}, []string{"elixir_groups.1", "elixir_groups.2", "food"}},
		"flask seen: required": {[]int64{8001, 8002, 8003}, []string{"flask", "elixir_groups.1", "elixir_groups.2", "food"}, nil},
	} {
		got := c.CheckPrep(card, snapshot(tc.auras...), nil)
		if !got.Measured || !slices.Equal(got.Required, tc.required) || !slices.Equal(got.Missing, tc.missing) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Every listed group (no count) keeps one requirement per group.
	delete(melee(doc), "elixirGroupsRequired")
	c = load(t, writePrep(t, doc))
	card, _ = c.PrepCardFor("", "WARRIOR", "dps")
	if got := c.CheckPrep(card, snapshot(8010), nil); !slices.Equal(got.Missing, []string{"elixir_group.agility", "food"}) {
		t.Errorf("every group: %+v", got)
	}
}

// The README says what the loader and CheckPrep do: a required only list may
// name a retired item beside one a pull can show, and "any flask" leaves a
// player with no flask aura unmeasured while the catalogue has a flask with
// no aura id. No earlier line may say otherwise.
func TestPrepReadmeAgreesOnRetiredItemsAndAnyFlask(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(seedDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(b)), " ")
	for _, gone := range []string{
		"an `only` item that is retired or has no aura id",
		"so a player on it would be charged",
	} {
		if strings.Contains(text, gone) {
			t.Errorf("README still says %q", gone)
		}
	}
	for _, want := range []string{
		"an `only` item that is not retired and has no aura id",
		"an `only` list of retired items only",
		"a list of retired items only is refused",
		"\"any flask\"), a player with no flask aura is left unmeasured for the flask",
		"the flask requirement is left out for him (unmeasured), never charged",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("README does not say %q", want)
		}
	}
}
