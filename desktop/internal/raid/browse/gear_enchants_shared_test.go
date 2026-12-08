package browse

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The score and the gear page read an enchant tuple through one rule
// (model.GearSlot.Enchants). A tuple it refuses leaves the check unmeasured
// and the row without enchant keys: never a penalty on one side and a blank
// row on the other.
func TestGearRowAndScoreAgreeOnAnUnreadableTuple(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	rules := enchantRulesForTest(t, nil)
	for _, tuple := range []string{"(0,0,1)", "(1900,0,1)", "(6101,6201,6301)", "(-0,0,0)", "(0,1000000,0)", "(1000000,0,0)", "(0,1000001,0)"} {
		c := wornGear(p.ID)
		c.Gear[4].Extra = []string{tuple, "()", "()"} // chest: required
		c.Gear[14].Extra = []string{"()", "()", "()"} // back: required, bare
		if check := rules().Check(c); check.Measured || check.MissingPosition(4) || check.MissingPosition(14) {
			t.Errorf("%s: scored %+v", tuple, check)
		}
		for i, row := range gearRows(t, GearExtra{Enchants: rules}, []model.Actor{p}, model.Fight{ID: "start:1", Combatants: []model.Combatant{c}})[0] {
			row := row.(map[string]any)
			if _, ok := row["missingEnchant"]; ok {
				t.Errorf("%s: row %d marked while the check is unmeasured", tuple, i)
			}
			_, id := row["enchantId"]
			_, temp := row["tempEnchantId"]
			_, name := row["enchantName"]
			if i == 4 && (id || temp || name) {
				t.Errorf("%s: unreadable chest row carries enchant keys: %v", tuple, row)
			}
			if i != 4 && !id {
				t.Errorf("%s: readable row %d lost its enchant id", tuple, i)
			}
		}
	}
}

// An enchant id travels under the item id's wire bound: the longest id the
// shared reader accepts must pass it, so a row the score read is never dropped.
func TestLongestReadableEnchantIDFitsTheWireItemBound(t *testing.T) {
	longest := strings.Repeat("9", model.MaxEnchantDigits)
	permanent, temporary, ok := model.GearSlot{Extra: []string{"(" + longest + "," + longest + ",0)"}}.Enchants()
	if !ok || permanent != temporary {
		t.Fatalf("longest id not read: %d %d %v", permanent, temporary, ok)
	}
	bound := wireSchema["gearLimits"].Fields["itemId"]
	if err := validateRule(bound, permanent, "gear.enchantId"); err != nil {
		t.Fatalf("the reader accepts %d, the wire refuses it: %v", permanent, err)
	}
	if _, _, ok := (model.GearSlot{Extra: []string{"(1" + longest + ",0,0)"}}).Enchants(); ok {
		t.Fatal("an id one digit longer was read")
	}
}
