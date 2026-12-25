package cfg_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// wornSet is a full 19-entry gear list: every position holds an item and every
// item is enchanted. Tests then remove what they need.
func wornSet() model.Combatant {
	c := model.Combatant{PlayerID: "Player-1-00000001"}
	for i := 0; i < 19; i++ {
		c.Gear = append(c.Gear, model.GearSlot{ItemID: int64(900001 + i), ItemLevel: 60, Extra: []string{"(1900,0,0)", "()", "()"}})
	}
	return c
}

func TestEnchantSeedListsTheRuledSlots(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	want := []string{"back", "chest", "wrist", "hands", "feet", "main_hand"}
	if !reflect.DeepEqual(c.Enchants.EnchantableSlots, want) {
		t.Fatalf("slots = %v, want %v", c.Enchants.EnchantableSlots, want)
	}
	if got := c.EnchantRules().Check(wornSet()); !got.Measured || !reflect.DeepEqual(got.Required, want) || len(got.Missing) != 0 {
		t.Fatalf("fully enchanted set: %+v", got)
	}
}

func TestEnchantCheckReadsEachSlotAtItsListPosition(t *testing.T) {
	t.Parallel()
	// Every allowed name, not only the ones the seed lists.
	dir := copyData(t)
	change(t, dir, "enchants.json", func(d map[string]any) {
		d["enchantable_slots"] = []any{"head", "neck", "shoulder", "back", "chest", "wrist", "hands", "legs", "feet", "main_hand"}
	})
	rules := load(t, dir).EnchantRules()
	for position, slot := range map[int]string{0: "head", 1: "neck", 2: "shoulder", 14: "back", 4: "chest", 8: "wrist", 9: "hands", 6: "legs", 7: "feet", 15: "main_hand"} {
		worn := wornSet()
		worn.Gear[position].Extra = []string{"()", "()", "()"}
		got := rules.Check(worn)
		if !got.Measured || !reflect.DeepEqual(got.Missing, []string{slot}) || !got.MissingPosition(position) {
			t.Errorf("position %d: %+v, want missing %s", position, got, slot)
		}
		for other := 0; other < 19; other++ {
			if other != position && got.MissingPosition(other) {
				t.Errorf("position %d: also marks position %d", position, other)
			}
		}
	}
	// Positions outside the list never count, whatever they hold.
	for _, position := range []int{3, 5, 10, 11, 12, 13, 16, 17, 18} {
		worn := wornSet()
		worn.Gear[position].Extra = []string{"()", "()", "()"}
		if got := rules.Check(worn); !got.Measured || len(got.Missing) != 0 {
			t.Errorf("unlisted position %d counted: %+v", position, got)
		}
	}
}

// The seed leaves head, shoulder and legs (and neck) out: a bare item there
// costs nothing until an officer adds the name.
func TestEnchantSeedDoesNotRequireHeadShoulderOrLegs(t *testing.T) {
	t.Parallel()
	rules := load(t, seedDir).EnchantRules()
	worn := wornSet()
	for _, position := range []int{0, 1, 2, 6} {
		worn.Gear[position].Extra = []string{"()", "()", "()"}
	}
	got := rules.Check(worn)
	if !got.Measured || len(got.Missing) != 0 || len(got.Required) != 6 {
		t.Fatalf("%+v", got)
	}
	for _, position := range []int{0, 1, 2, 6} {
		if got.MissingPosition(position) {
			t.Errorf("position %d marked", position)
		}
	}
}

func TestEnchantCheckRules(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	rules := c.EnchantRules()
	t.Run("empty required slot is missing, with no item to mark", func(t *testing.T) {
		worn := wornSet()
		worn.Gear[15] = model.GearSlot{Extra: []string{"()", "()", "()"}}
		got := rules.Check(worn)
		if !got.Measured || !reflect.DeepEqual(got.Missing, []string{"main_hand"}) || len(got.Required) != 6 || got.MissingPosition(15) {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("temporary enchant is not a permanent one", func(t *testing.T) {
		worn := wornSet()
		worn.Gear[15].Extra = []string{"(0,2506,0)", "()", "()"}
		if got := rules.Check(worn); !reflect.DeepEqual(got.Missing, []string{"main_hand"}) {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("missing slots come in report order", func(t *testing.T) {
		worn := wornSet()
		for _, p := range []int{15, 4, 14, 7} {
			worn.Gear[p].Extra = []string{"()", "()", "()"}
		}
		if got := rules.Check(worn); !reflect.DeepEqual(got.Missing, []string{"back", "chest", "feet", "main_hand"}) {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("unreadable enchant field is not measured", func(t *testing.T) {
		worn := wornSet()
		worn.Gear[4].Extra = []string{"(1900,0)", "()", "()"}
		if got := rules.Check(worn); got.Measured || got.Missing != nil || got.Required != nil {
			t.Fatalf("%+v", got)
		}
	})
	// A tuple that is not "(permanent,temporary,0)" is an unknown layout: it
	// must not be read as "no enchant" (a false penalty) nor as an enchant.
	t.Run("malformed tuple is not measured", func(t *testing.T) {
		for _, tuple := range []string{"(0,0,1)", "(1900,0,1)", "(-0,0,0)", "(1900,0,-0)", "(6101,6201,6301)", "(0,1000000,0)", "(1000000,0,0)"} {
			worn := wornSet()
			worn.Gear[4].Extra = []string{tuple, "()", "()"}
			if got := rules.Check(worn); got.Measured || got.Missing != nil || got.Required != nil || got.MissingPosition(4) {
				t.Errorf("chest %s: %+v", tuple, got)
			}
		}
	})
	t.Run("another list length is not measured", func(t *testing.T) {
		for _, n := range []int{0, 18, 20} {
			worn := wornSet()
			for len(worn.Gear) < n {
				worn.Gear = append(worn.Gear, worn.Gear[0])
			}
			worn.Gear = worn.Gear[:n]
			for i := range worn.Gear {
				worn.Gear[i].Extra = []string{"()", "()", "()"}
			}
			if got := rules.Check(worn); got.Measured || got.MissingPosition(0) {
				t.Fatalf("length %d: %+v", n, got)
			}
		}
	})
	t.Run("nothing worn in any required slot is measured, all missing", func(t *testing.T) {
		worn := wornSet()
		for _, p := range []int{0, 2, 14, 4, 8, 9, 6, 7, 15} {
			worn.Gear[p] = model.GearSlot{Extra: []string{"()", "()", "()"}}
		}
		if got := rules.Check(worn); !got.Measured || len(got.Missing) != 6 || len(got.Required) != 6 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("zero rules check nothing", func(t *testing.T) {
		worn := wornSet()
		worn.Gear[0].Extra = []string{"()", "()", "()"}
		if got := (cfg.EnchantRules{}).Check(worn); got.Measured || got.MissingPosition(0) {
			t.Fatalf("%+v", got)
		}
	})
}

func TestEnchantRulesFollowTheFile(t *testing.T) {
	t.Parallel()
	dir := copyData(t)
	change(t, dir, "enchants.json", func(d map[string]any) {
		d["enchantable_slots"] = []any{"main_hand", "neck"}
		d["known_enchants"] = []any{map[string]any{"id": 1900, "name": "Crusader"}}
	})
	rules := load(t, dir).EnchantRules()
	worn := wornSet()
	for i := range worn.Gear {
		worn.Gear[i].Extra = []string{"()", "()", "()"}
	}
	got := rules.Check(worn)
	if !reflect.DeepEqual(got.Missing, []string{"neck", "main_hand"}) || !got.MissingPosition(1) || got.MissingPosition(0) {
		t.Fatalf("%+v", got)
	}
	if rules.Name(1900) != "Crusader" || rules.Name(1901) != "" {
		t.Fatalf("names: %q %q", rules.Name(1900), rules.Name(1901))
	}
	change(t, dir, "enchants.json", func(d map[string]any) { d["enchantable_slots"] = []any{} })
	if got := load(t, dir).EnchantRules().Check(worn); got.Measured {
		t.Fatalf("an empty list must check nothing: %+v", got)
	}
}

func TestEnchantFileRefusals(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(map[string]any){
		"unknown slot":    func(d map[string]any) { d["enchantable_slots"] = []any{"head", "finger"} },
		"off hand":        func(d map[string]any) { d["enchantable_slots"] = []any{"off_hand"} },
		"duplicate slot":  func(d map[string]any) { d["enchantable_slots"] = []any{"head", "head"} },
		"zero enchant id": func(d map[string]any) { d["known_enchants"] = []any{map[string]any{"id": 0, "name": "x"}} },
		"duplicate id": func(d map[string]any) {
			d["known_enchants"] = []any{map[string]any{"id": 5, "name": "x"}, map[string]any{"id": 5, "name": "y"}}
		},
		"blank name": func(d map[string]any) { d["known_enchants"] = []any{map[string]any{"id": 5, "name": " "}} },
		"overlong name": func(d map[string]any) {
			d["known_enchants"] = []any{map[string]any{"id": 5, "name": strings.Repeat("x", 81)}}
		},
		"missing slots key": func(d map[string]any) { delete(d, "enchantable_slots") },
		"missing names key": func(d map[string]any) { delete(d, "known_enchants") },
		"unknown key":       func(d map[string]any) { d["off_hand"] = true },
		"unknown entry key": func(d map[string]any) {
			d["known_enchants"] = []any{map[string]any{"id": 5, "name": "x", "slot": "head"}}
		},
		"wrong schema": func(d map[string]any) { d["schema"] = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "enchants.json", edit)
			refusedField(t, dir, "enchants.json", "")
		})
	}
	t.Run("largest id and longest name load", func(t *testing.T) {
		dir := copyValidationData(t)
		change(t, dir, "enchants.json", func(d map[string]any) {
			d["known_enchants"] = []any{map[string]any{"id": 1000000, "name": strings.Repeat("x", 80)}}
		})
		load(t, dir)
	})
}

func TestEnchantSnapshotIsDetached(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	c.Enchants.EnchantableSlots[0] = "neck"
	c.Enchants.EnchantableSlots = c.Enchants.EnchantableSlots[:1]
	worn := wornSet()
	worn.Gear[14].Extra = []string{"()", "()", "()"}
	if got := c.EnchantRules().Check(worn); !reflect.DeepEqual(got.Missing, []string{"back"}) {
		t.Fatalf("editing the exported copy changed the rules: %+v", got)
	}
}

// The seed names the enchants the game client knows; a name is display text,
// so a template placeholder must never reach the page.
func TestEnchantSeedNamesKnownEnchants(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	rules := c.EnchantRules()
	if rules.Name(1900) != "Crusader" || rules.Name(803) != "Fiery Weapon" || rules.Name(999999) != "" {
		t.Fatalf("names: %q %q %q", rules.Name(1900), rules.Name(803), rules.Name(999999))
	}
	if len(c.Enchants.KnownEnchants) < 200 {
		t.Fatalf("known enchants = %d", len(c.Enchants.KnownEnchants))
	}
	for _, e := range c.Enchants.KnownEnchants {
		if strings.Contains(e.Name, "$") {
			t.Errorf("enchant %d has a template name %q", e.ID, e.Name)
		}
	}
}
