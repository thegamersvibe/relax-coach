package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"testing"
)

func TestGearWriterCapsFirstAndLaterSnapshots(t *testing.T) {
	for _, tc := range []struct {
		field string
		cap   int
	}{{"talents", 200}, {"gear", 40}, {"itemId", 1000000}, {"itemLevel", 1000}} {
		for _, count := range []int{tc.cap, tc.cap + 1} {
			for _, later := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/later=%t", tc.field, count, later), func(t *testing.T) {
					p := mt.Player("Synthetic gear")
					c := model.Combatant{PlayerID: p.ID, Gear: []model.GearSlot{{ItemID: 1, ItemLevel: 1}}}
					switch tc.field {
					case "talents":
						c.Talents = make([][3]int64, count)
					case "gear":
						c.Gear = make([]model.GearSlot, count)
					case "itemId":
						c.Gear[0].ItemID = int64(count)
					case "itemLevel":
						c.Gear[0].ItemLevel = int64(count)
					}
					f := model.Fight{ID: "start:1", Combatants: []model.Combatant{c}}
					if later {
						first := c
						first.Talents = nil
						first.Gear = make([]model.GearSlot, 40)
						f.Combatants = append([]model.Combatant{first}, f.Combatants...)
					}
					out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{f})
					if count == tc.cap {
						if err != nil || len(out) != 1 {
							t.Fatalf("at cap: %v", err)
						}
					} else if err == nil || len(out) != 0 {
						t.Fatalf("over cap emitted %d: %v", len(out), err)
					}
				})
			}
		}
	}
}
func TestGearChangedSlotCountUsesFirstList(t *testing.T) {
	p := mt.Player("Synthetic gear")
	for _, size := range []int{1, 2} {
		first := model.Combatant{PlayerID: p.ID, Gear: make([]model.GearSlot, size)}
		later := model.Combatant{PlayerID: p.ID, Gear: []model.GearSlot{{ItemID: 1}, {ItemID: 2}}}
		out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{{ID: "start:1", Combatants: []model.Combatant{first, later}}})
		if size == 2 {
			if err != nil || len(out) != 1 {
				t.Fatal("at length", err)
			}
		} else if err == nil || len(out) != 0 {
			t.Fatal("too many changed slots emitted", err)
		}
	}
}
func TestGearSiteSnapshotIncludesCountProjection(t *testing.T) {
	snapshot := readSiteSnapshot(t)
	if _, ok := snapshot.Rules["gearLimits"]; !ok {
		t.Fatal("site snapshot omits extra count projection")
	}
	checkSiteSchemaSnapshot(t)
}

func TestGearCountSchemaBoundaries(t *testing.T) {
	caps := map[string]int{"talents": 200, "gear": 40, "slots": 40, "itemId": 1000000, "itemLevel": 1000}
	for key, cap := range caps {
		value := object{}
		for k := range caps {
			value[k] = 0
		}
		value[key] = cap
		if err := validateWire("gearLimits", value); err != nil {
			t.Fatal(err)
		}
		value[key] = cap + 1
		if err := validateWire("gearLimits", value); err == nil {
			t.Fatalf("%s over cap accepted", key)
		}
	}
}
