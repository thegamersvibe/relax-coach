package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func enchantRulesForTest(t *testing.T, edit func(*cfg.Config)) func() cfg.EnchantRules {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := c.Snapshot()
	if edit != nil {
		edit(&snapshot)
	}
	rules := snapshot.EnchantRules()
	return func() cfg.EnchantRules { return rules }
}

// wornGear is the 19-entry list of a snapshot: every item enchanted with 1900.
func wornGear(playerID string) model.Combatant {
	c := model.Combatant{PlayerID: playerID}
	for i := 0; i < 19; i++ {
		c.Gear = append(c.Gear, model.GearSlot{ItemID: int64(810001 + i), ItemLevel: 60, Extra: []string{"(1900,0,0)", "()", "()"}})
	}
	return c
}

func gearRows(t *testing.T, x GearExtra, players []model.Actor, fights ...model.Fight) [][]any {
	t.Helper()
	got, err := x.Write(Night{Players: players}, fights)
	if err != nil || len(got) != 1 {
		t.Fatalf("write: %v, %d objects", err, len(got))
	}
	var out [][]any
	for _, p := range got[0].Value["players"].([]any) {
		out = append(out, p.(map[string]any)["gear"].([]any))
	}
	return out
}

func TestGearRowsCarryEnchantIdsAndTheMissingMark(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	c := wornGear(p.ID)
	c.Gear[0].Extra = []string{"()", "()", "()"}                  // head: required, none
	c.Gear[1].Extra = []string{"()", "()", "()"}                  // neck: not required
	c.Gear[15].Extra = []string{"(803,2506,0)", "()", "()"}       // main hand: both
	c.Gear[16].Extra = []string{"(0,2506,0)", "()", "()"}         // off hand: temporary only, not required
	c.Gear[7] = model.GearSlot{Extra: []string{"()", "()", "()"}} // feet: empty slot
	c.Gear[9].Extra = []string{"(1900,0)", "()", "()"}            // hands: unreadable
	x := GearExtra{Enchants: enchantRulesForTest(t, func(c *cfg.Config) {
		c.Enchants.KnownEnchants = []cfg.KnownEnchant{{ID: 803, Name: "Fiery Weapon"}}
		c.Enchants.EnchantableSlots = []string{"head", "feet", "main_hand", "back"}
	})}
	rows := gearRows(t, x, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0]
	base := func(i int) map[string]any {
		return map[string]any{"slot": i, "itemId": c.Gear[i].ItemID, "itemLevel": c.Gear[i].ItemLevel, "enchant": nil, "tempEnchant": nil, "equipSlot": i}
	}
	with := func(i int, extra map[string]any) map[string]any {
		row := base(i)
		for k, v := range extra {
			row[k] = v
		}
		return row
	}
	want := map[int]map[string]any{
		0:  with(0, map[string]any{"enchantId": int64(0), "missingEnchant": true}),
		1:  with(1, map[string]any{"enchantId": int64(0)}),
		7:  with(7, map[string]any{"enchantId": int64(0)}),
		9:  base(9),
		14: with(14, map[string]any{"enchantId": int64(1900)}),
		15: with(15, map[string]any{"enchantId": int64(803), "enchantName": "Fiery Weapon", "tempEnchantId": int64(2506)}),
		16: with(16, map[string]any{"enchantId": int64(0), "tempEnchantId": int64(2506)}),
	}
	for i, w := range want {
		if !reflect.DeepEqual(rows[i], w) {
			t.Errorf("row %d = %#v, want %#v", i, rows[i], w)
		}
	}
}

// One unreadable required field leaves the whole check unmeasured, so no row
// may be marked from the part that could be read.
func TestGearRowsAreNotMarkedWhenTheCheckIsUnmeasured(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	for name, c := range map[string]model.Combatant{
		"unreadable required field": func() model.Combatant {
			c := wornGear(p.ID)
			c.Gear[0].Extra = []string{"()", "()", "()"}
			c.Gear[4].Extra = []string{"(1900,0)", "()", "()"}
			return c
		}(),
		"another list length": func() model.Combatant {
			c := wornGear(p.ID)
			c.Gear = c.Gear[:18]
			c.Gear[0].Extra = []string{"()", "()", "()"}
			return c
		}(),
	} {
		for _, x := range []GearExtra{{Enchants: enchantRulesForTest(t, nil)}, {}} {
			for i, row := range gearRows(t, x, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0] {
				if _, ok := row.(map[string]any)["missingEnchant"]; ok {
					t.Errorf("%s: row %d marked", name, i)
				}
				if _, ok := row.(map[string]any)["equipSlot"]; ok && len(c.Gear) != 19 {
					t.Errorf("%s: row %d names a slot in an unknown layout", name, i)
				}
			}
		}
	}
}

// Without rules the ids are still written; nothing is marked.
func TestGearRowsWithoutRulesCarryIdsOnly(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	c := wornGear(p.ID)
	c.Gear[0].Extra = []string{"()", "()", "()"}
	rows := gearRows(t, GearExtra{}, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0]
	want := map[string]any{"slot": 0, "itemId": c.Gear[0].ItemID, "itemLevel": c.Gear[0].ItemLevel, "enchant": nil, "tempEnchant": nil, "equipSlot": 0, "enchantId": int64(0)}
	if !reflect.DeepEqual(rows[0], want) {
		t.Fatalf("row = %#v, want %#v", rows[0], want)
	}
}

// A dropped out-of-range item compacts "slot"; equipSlot and the mark must
// stay with the item they were read from.
func TestGearEnchantMarksFollowTheItemWhenRowsCompact(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	c := wornGear(p.ID)
	c.Gear[3].ItemID = 1000001 // shirt: beyond the site's item bound, dropped
	c.Gear[14].Extra = []string{"()", "()", "()"}
	rows := gearRows(t, GearExtra{Enchants: enchantRulesForTest(t, nil)}, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0]
	if len(rows) != 18 {
		t.Fatalf("rows = %d", len(rows))
	}
	for i, row := range rows {
		r := row.(map[string]any)
		equip := i
		if i >= 3 {
			equip = i + 1
		}
		_, marked := r["missingEnchant"]
		if r["slot"] != i || r["equipSlot"] != equip || r["itemId"] != c.Gear[equip].ItemID || marked != (equip == 14) {
			t.Errorf("row %d: %#v", i, r)
		}
	}
}

// The ids come from the first snapshot, like the items beside them; an
// enchant added later in the night is not a recorded gear change.
func TestGearEnchantIdsComeFromTheFirstSnapshot(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	first, later := wornGear(p.ID), wornGear(p.ID)
	first.Gear[14].Extra = []string{"()", "()", "()"}
	got, err := (GearExtra{Enchants: enchantRulesForTest(t, nil)}).Write(Night{Players: []model.Actor{p}}, []model.Fight{
		{ID: "start:1", Combatants: []model.Combatant{first}}, {ID: "start:2", Combatants: []model.Combatant{later}}})
	if err != nil {
		t.Fatal(err)
	}
	row := got[0].Value["players"].([]any)[0].(map[string]any)
	if back := row["gear"].([]any)[14].(map[string]any); back["enchantId"] != int64(0) || back["missingEnchant"] != true {
		t.Fatalf("back = %#v", back)
	}
	if len(row["changes"].([]any)) != 0 {
		t.Fatalf("changes = %#v", row["changes"])
	}
}

func TestGearEnchantIdBeyondTheBoundIsNotWritten(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	c := wornGear(p.ID)
	c.Gear[0].Extra = []string{"(1000001,1000001,0)", "()", "()"}
	c.Gear[2].Extra = []string{"(999999,999999,0)", "()", "()"} // the longest id the shared reader takes
	rows := gearRows(t, GearExtra{Enchants: enchantRulesForTest(t, nil)}, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0]
	head, shoulder := rows[0].(map[string]any), rows[2].(map[string]any)
	_, id := head["enchantId"]
	_, temp := head["tempEnchantId"]
	_, marked := head["missingEnchant"]
	if id || temp || marked {
		t.Fatalf("head = %#v", head)
	}
	if shoulder["enchantId"] != int64(999999) || shoulder["tempEnchantId"] != int64(999999) {
		t.Fatalf("shoulder = %#v", shoulder)
	}
	// Each id is bounded on its own: one id over the bound leaves the field unread.
	for _, tuple := range []string{"(1000001,0,0)", "(1900,1000001,0)", "(1000000,0,0)", "(1900,1000000,0)"} {
		c.Gear[0].Extra = []string{tuple, "()", "()"}
		head := gearRows(t, GearExtra{Enchants: enchantRulesForTest(t, nil)}, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0][0].(map[string]any)
		_, id := head["enchantId"]
		_, temp := head["tempEnchantId"]
		if id || temp {
			t.Fatalf("%s: head = %#v", tuple, head)
		}
	}
}
