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

// The shipped rules require nothing: until officers tick requirements, the
// consumables measure stays unmeasured for every role and spec.
func TestPrepRulesSeedTicksNothing(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	r := c.PrepRules
	if r.Source != "item/aura ids from client data build 1.60.1.71139; role cards from the Forever stacking rules" {
		t.Fatalf("source = %q", r.Source)
	}
	if len(r.Roles) != 5 || len(r.Specs) != 0 || len(r.Catalogue) == 0 {
		t.Fatalf("roles=%d specs=%d catalogue=%d", len(r.Roles), len(r.Specs), len(r.Catalogue))
	}
	for role, card := range r.Roles {
		if card.Ticked() || card.PotionShown {
			t.Errorf("role card %s ships ticked: %+v", role, card)
		}
	}
	snapshot := model.Combatant{PlayerID: "Player-1-00000001", Auras: []model.Aura{{SpellID: r.Catalogue[0].AuraIDs[0]}}}
	for _, p := range c.Specs.Profiles {
		for _, role := range p.Roles {
			card, ok := c.PrepCardFor(p.ID, p.ClassName, role)
			if ok && c.CheckPrep(card, snapshot, nil).Measured {
				t.Errorf("%s as %s: measured with the shipped rules", p.ID, role)
			}
		}
	}
}

func TestPrepRulesSeedCatalogueShape(t *testing.T) {
	t.Parallel()
	r := load(t, seedDir).PrepRules
	for _, it := range r.Catalogue {
		if it.Retired {
			t.Errorf("%d: retired in the seed", it.ItemID)
		}
		switch it.Category {
		case "flask", "elixir", "food":
			if len(it.AuraIDs) == 0 && it.Category != "flask" {
				t.Errorf("%d: %s without an aura id", it.ItemID, it.Category)
			}
		case "weapon":
			if len(it.TempEnchantIDs) == 0 || len(it.AuraIDs) != 0 {
				t.Errorf("%d: weapon buff needs temporary enchant ids only", it.ItemID)
			}
		}
	}
}

// Owner ruling: the seven elixirs that had no stat group get the groups their
// aura grants in the client data (build 1.60.1.71139), matched on the item id.
// Potion of Demon Slaying (9224) grants attack power against demons only, so it
// stays ungrouped. Elixir of the Sages (13447) and Forever's Elixir of Sages
// (250338) are two items and both stay.
func TestPrepRulesSeedElixirStatGroups(t *testing.T) {
	r := load(t, seedDir).PrepRules
	want := map[int64][]string{
		8949: {"agility"}, 3390: {"agility"}, 2457: {"agility"},
		2454: {"strength"}, 3391: {"strength"},
		13447:  {"intellect", "spirit"},
		9224:   nil,
		250338: {"crit"},
	}
	seen := map[int64]bool{}
	var ungrouped []int64
	for _, it := range r.Catalogue {
		if it.Category == "elixir" && len(it.Groups) == 0 {
			ungrouped = append(ungrouped, it.ItemID)
		}
		groups, ok := want[it.ItemID]
		if !ok {
			continue
		}
		seen[it.ItemID] = true
		if it.Category != "elixir" || !slices.Equal(it.Groups, groups) {
			t.Errorf("%d (%s): category %s groups %v, want elixir %v", it.ItemID, it.Name, it.Category, it.Groups, groups)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("items found %v, want all of %v", seen, want)
	}
	if !slices.Equal(ungrouped, []int64{9224}) {
		t.Errorf("ungrouped elixirs %v, want only Potion of Demon Slaying (9224)", ungrouped)
	}
}

// syntheticPrep is an invented document: ids, names and cards are not game data.
func syntheticPrep() map[string]any {
	off := map[string]any{"required": false}
	none := map[string]any{"flask": off, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": off, "potionShown": false}
	melee := map[string]any{"flask": map[string]any{"required": true}, "elixir": off, "elixirGroups": []any{"agility", "crit"},
		"food": map[string]any{"required": true}, "weaponBuff": map[string]any{"required": true}, "potionShown": true}
	return map[string]any{
		"schema": 1, "version": "1.0.0", "source": "synthetic",
		"groups": []any{map[string]any{"id": "agility", "name": "Synthetic agility"}, map[string]any{"id": "crit", "name": "Synthetic crit"}, map[string]any{"id": "family", "name": "Synthetic family"}},
		"catalogue": []any{
			map[string]any{"itemId": 9001, "name": "Synthetic Flask", "category": "flask", "auraIds": []any{8001}},
			map[string]any{"itemId": 9002, "name": "Synthetic Elixir", "category": "elixir", "auraIds": []any{8002}, "groups": []any{"agility", "crit"}},
			map[string]any{"itemId": 9003, "name": "Synthetic Food", "category": "food", "auraIds": []any{8003}},
			map[string]any{"itemId": 9004, "name": "Synthetic Stone", "category": "weapon", "tempEnchantIds": []any{7001}},
			map[string]any{"itemId": 9005, "name": "Synthetic Old Elixir", "category": "elixir", "auraIds": []any{8005}, "groups": []any{"crit"}, "retired": true},
			map[string]any{"itemId": 9006, "name": "Synthetic Trinket Drink", "category": "other", "auraIds": []any{8006}, "groups": []any{"family"}},
			map[string]any{"itemId": 9007, "name": "Synthetic Potion", "category": "potion"},
		},
		"dpsCards": map[string]any{"WARRIOR": "melee", "MAGE.frost": "caster"},
		"roles":    map[string]any{"melee": melee, "ranged": none, "caster": none, "healer": none, "tank": none},
		"specs":    map[string]any{"WARRIOR.fury": map[string]any{"flask": map[string]any{"required": true, "only": []any{9001}}, "elixir": off, "elixirGroups": []any{}, "food": off, "weaponBuff": off, "potionShown": false}},
	}
}

func writePrep(t *testing.T, doc map[string]any) string {
	t.Helper()
	return writePrepIn(t, copyValidationData(t), doc)
}

func writePrepIn(t *testing.T, dir string, doc map[string]any) string {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prep-rules.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPrepRulesSyntheticDocumentLoads(t *testing.T) {
	t.Parallel()
	c := load(t, writePrep(t, syntheticPrep()))
	if card, ok := c.PrepCardFor("WARRIOR.fury", "WARRIOR", "tank"); !ok || len(card.Flask.Only) != 1 {
		t.Fatalf("spec card not chosen: %+v %v", card, ok)
	}
	if card, ok := c.PrepCardFor("WARRIOR.arms", "", "dps"); !ok || len(card.ElixirGroups) != 2 {
		t.Fatalf("dps class card not chosen: %+v %v", card, ok)
	}
	if _, ok := c.PrepCardFor("", "DRUID", "dps"); ok {
		t.Fatal("a dps with no dpsCards entry got a card")
	}
	if _, ok := c.PrepCardFor("", "", "unknown"); ok {
		t.Fatal("an unknown role got a card")
	}
	// The returned config is detached: editing it changes no later lookup.
	c.PrepRules.Catalogue[0].AuraIDs[0] = 1
	c.PrepRules.Roles["melee"].ElixirGroups[0] = "edited"
	again := c.Snapshot()
	if again.PrepRules.Catalogue[0].AuraIDs[0] != 8001 || again.PrepRules.Roles["melee"].ElixirGroups[0] != "agility" {
		t.Fatal("snapshot shares nested prep rules")
	}
}

// What cannot be met is refused only where it is required: an unticked pick may
// keep a list, and the catalogue may hold items the log cannot show.
func TestPrepRulesUnreadableItemsAreFineWhenNotRequired(t *testing.T) {
	t.Parallel()
	doc := syntheticPrep()
	doc["catalogue"] = append(doc["catalogue"].([]any), map[string]any{"itemId": 9008, "name": "Synthetic Unreadable", "category": "flask"})
	roles := doc["roles"].(map[string]any)
	roles["tank"].(map[string]any)["flask"] = map[string]any{"required": false, "only": []any{9008}}
	roles["tank"].(map[string]any)["elixir"] = map[string]any{"required": false, "only": []any{9005}}
	if _, err := cfg.Load(writePrep(t, doc)); err != nil {
		t.Fatalf("unticked lists refused: %v", err)
	}
}

// The longest temporary enchant id the gear reader can return is accepted.
func TestPrepRulesLongestReadableTempEnchantID(t *testing.T) {
	t.Parallel()
	doc := syntheticPrep()
	doc["catalogue"].([]any)[3].(map[string]any)["tempEnchantIds"] = []any{999999}
	roles := doc["roles"].(map[string]any)
	roles["melee"].(map[string]any)["weaponBuff"] = map[string]any{"required": true, "only": []any{9004}}
	if _, err := cfg.Load(writePrep(t, doc)); err != nil {
		t.Fatalf("a six-digit temporary enchant id refused: %v", err)
	}
}

// A lookup's card is the caller's own: editing it changes no later lookup.
func TestPrepCardForReturnsADetachedCard(t *testing.T) {
	t.Parallel()
	c := load(t, writePrep(t, syntheticPrep()))
	for _, key := range [][3]string{{"WARRIOR.fury", "WARRIOR", "tank"}, {"WARRIOR.arms", "", "dps"}} {
		card, ok := c.PrepCardFor(key[0], key[1], key[2])
		if !ok {
			t.Fatalf("%v: no card", key)
		}
		if len(card.Flask.Only) > 0 {
			card.Flask.Only[0] = 1
		}
		if len(card.ElixirGroups) > 0 {
			card.ElixirGroups[0] = "edited"
		}
		again, _ := c.PrepCardFor(key[0], key[1], key[2])
		if len(again.Flask.Only) > 0 && again.Flask.Only[0] == 1 || len(again.ElixirGroups) > 0 && again.ElixirGroups[0] == "edited" {
			t.Errorf("%v: the lookup shares its lists: %+v", key, again)
		}
	}
}

func TestPrepRulesLoaderRefusals(t *testing.T) {
	t.Parallel()
	item := func(d map[string]any, i int) map[string]any { return d["catalogue"].([]any)[i].(map[string]any) }
	melee := func(d map[string]any) map[string]any { return d["roles"].(map[string]any)["melee"].(map[string]any) }
	noAura := func(d map[string]any, id int, category string) {
		d["catalogue"] = append(d["catalogue"].([]any), map[string]any{"itemId": id, "name": "Synthetic Unreadable", "category": category})
	}
	for name, tc := range map[string]struct {
		edit func(map[string]any)
		want string
	}{
		"unknown category":   {func(d map[string]any) { item(d, 0)["category"] = "scroll_case" }, "category"},
		"unknown item group": {func(d map[string]any) { item(d, 1)["groups"] = []any{"stamina"} }, "groups"},
		"group on a flask":   {func(d map[string]any) { item(d, 0)["groups"] = []any{"crit"} }, "groups"},
		"duplicate item id":  {func(d map[string]any) { item(d, 1)["itemId"] = 9001 }, "itemId"},
		"zero item id":       {func(d map[string]any) { item(d, 1)["itemId"] = 0 }, "itemId"},
		"blank name":         {func(d map[string]any) { item(d, 1)["name"] = " " }, "name"},
		"duplicate aura id":  {func(d map[string]any) { item(d, 1)["auraIds"] = []any{8002, 8002} }, "auraIds"},
		// The gear reader takes at most six digits, so a longer id could never be met.
		"temp enchant id of seven digits": {func(d map[string]any) { item(d, 3)["tempEnchantIds"] = []any{7001, 1000000} }, "tempEnchantIds"},
		"temp enchant on a food":          {func(d map[string]any) { item(d, 2)["tempEnchantIds"] = []any{7002} }, "tempEnchantIds"},
		"unknown item key":                {func(d map[string]any) { item(d, 0)["seen"] = 3 }, "unknown field"},
		"unknown top-level key":           {func(d map[string]any) { d["raidBuffs"] = []any{} }, "unknown field"},
		"unknown card key":                {func(d map[string]any) { melee(d)["offHandBuff"] = false }, "unknown field"},
		"missing card key":                {func(d map[string]any) { delete(melee(d), "potionShown") }, "required"},
		"unknown spec":                    {func(d map[string]any) { d["specs"].(map[string]any)["WARRIOR.berserker"] = melee(d) }, "unknown spec"},
		"missing role card":               {func(d map[string]any) { delete(d["roles"].(map[string]any), "tank") }, "roles"},
		"sixth role card":                 {func(d map[string]any) { d["roles"].(map[string]any)["support"] = melee(d) }, "roles"},
		"unknown card group":              {func(d map[string]any) { melee(d)["elixirGroups"] = []any{"stamina"} }, "elixirGroups"},
		"duplicate card group":            {func(d map[string]any) { melee(d)["elixirGroups"] = []any{"crit", "crit"} }, "elixirGroups"},
		"only names another type":         {func(d map[string]any) { melee(d)["flask"] = map[string]any{"required": true, "only": []any{9003}} }, "flask.only"},
		"only names an unknown item":      {func(d map[string]any) { melee(d)["food"] = map[string]any{"required": true, "only": []any{1}} }, "food.only"},
		"malformed dps key":               {func(d map[string]any) { d["dpsCards"].(map[string]any)["Warrior"] = "melee" }, "dpsCards"},
		"unknown dps card":                {func(d map[string]any) { d["dpsCards"].(map[string]any)["ROGUE"] = "tank" }, "dpsCards"},
		"bad group id":                    {func(d map[string]any) { d["groups"].([]any)[0].(map[string]any)["id"] = "Agility" }, "groups[0].id"},
		"null only":                       {func(d map[string]any) { melee(d)["flask"] = map[string]any{"required": true, "only": nil} }, "null"},
		"schema 2":                        {func(d map[string]any) { d["schema"] = 2 }, "schema"},
		// A requirement no pull can meet is refused: it would cost every player.
		"group with no elixir":          {func(d map[string]any) { melee(d)["elixirGroups"] = []any{"family"} }, "elixirGroups"},
		"group with a retired elixir":   {func(d map[string]any) { item(d, 1)["groups"] = []any{"agility"} }, "elixirGroups"},
		"group elixir without aura ids": {func(d map[string]any) { delete(item(d, 1), "auraIds") }, "elixirGroups"},
		"listed flask without aura ids": {func(d map[string]any) { delete(item(d, 0), "auraIds") }, "flask"},
		"listed food without aura ids": {func(d map[string]any) {
			noAura(d, 9008, "food")
			melee(d)["food"] = map[string]any{"required": true, "only": []any{9003, 9008}}
		}, "food.only"},
		"listed elixir is retired": {func(d map[string]any) { melee(d)["elixir"] = map[string]any{"required": true, "only": []any{9005}} }, "elixir.only"},
		"listed stone without enchant": {func(d map[string]any) {
			delete(item(d, 3), "tempEnchantIds")
			melee(d)["weaponBuff"] = map[string]any{"required": true, "only": []any{9004}}
		}, "weaponBuff.only"},
		"any food, none readable": {func(d map[string]any) { delete(item(d, 2), "auraIds") }, "food"},
	} {
		doc := syntheticPrep()
		tc.edit(doc)
		_, err := cfg.Load(writePrep(t, doc))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}
