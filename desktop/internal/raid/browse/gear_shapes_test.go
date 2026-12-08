package browse

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

type gearShape struct {
	name                  string
	width, talents, auras int
	triples, singletons   []int
}

// Collection shapes only, copied from field-map PR #84 (742eb51). Every scalar
// and identifier is invented; flat widths are NOT decoder dispatch keys.
var gearShapes = []gearShape{
	{"189a", 189, 19, 1, nil, []int{8}}, {"194a", 194, 19, 2, []int{6}, []int{0, 7, 14, 15}},
	{"195a", 195, 19, 0, []int{4, 7, 9, 15}, []int{2}}, {"195b", 195, 19, 3, nil, nil}, {"195c", 195, 19, 3, nil, []int{8}},
	{"199a", 199, 18, 4, []int{4, 9}, []int{15}}, {"199b", 199, 21, 0, []int{4, 6, 9}, nil},
	{"201a", 201, 18, 4, []int{4, 8, 15}, nil}, {"202a", 202, 18, 3, []int{4, 6, 7, 9, 17}, nil},
	{"204a", 204, 19, 4, []int{4, 7, 15}, nil}, {"206a", 206, 19, 2, []int{4, 6, 7, 8, 9, 15, 16}, nil},
	{"208a", 208, 15, 8, []int{4, 6, 7, 9, 17}, nil}, {"208b", 208, 18, 5, []int{4, 6, 7, 9, 17}, nil},
}

func gearShapeCombatant(t *testing.T, shape gearShape) model.Combatant {
	t.Helper()
	raw := []string{"COMBATANT_INFO", "Player-0-00000001"}
	for i := 0; i < 24; i++ {
		raw = append(raw, fmt.Sprint(1201+i))
	}
	talents := []string{}
	for i := 0; i < shape.talents; i++ {
		talents = append(talents, fmt.Sprintf("(%d,%d,%d)", 910001+i, 920001+i, i%5+1))
	}
	raw = append(raw, "["+strings.Join(talents, ",")+"]", "(7101,7102,7103,7104)")
	gear := []string{}
	for slot := 0; slot < 19; slot++ {
		extra0, extra1 := "()", "()"
		for _, i := range shape.triples {
			if i == slot {
				extra0 = fmt.Sprintf("(%d,%d,%d)", 6101+i, 6201+i, 6301+i)
			}
		}
		for _, i := range shape.singletons {
			if i == slot {
				extra1 = fmt.Sprintf("(%d)", 64001+i)
			}
		}
		gear = append(gear, fmt.Sprintf("(%d,%d,%s,%s,())", 810001+slot, 51+slot, extra0, extra1))
	}
	raw = append(raw, "["+strings.Join(gear, ",")+"]")
	auras := []string{}
	for i := 0; i < shape.auras; i++ {
		auras = append(auras, fmt.Sprintf("Player-0-%08X", i+2), fmt.Sprint(930001+i), fmt.Sprint(i+1))
	}
	raw = append(raw, "["+strings.Join(auras, ",")+"]", "7201", "7202", "7203", "7204")
	if len(raw) != 34 || strings.Count(strings.Join(raw, ","), ",")+1 != shape.width {
		t.Fatal("synthetic shape drift")
	}
	fields := []fixture.Field{}
	for _, s := range raw[1:] {
		fields = append(fields, fixture.Field(s))
	}
	var wire bytes.Buffer
	if err := fixture.Write(&wire, time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC), 2, "COMBATANT_INFO", fields...); err != nil {
		t.Fatal(err)
	}
	var report logfmt.ParseReport
	events := []model.Event{}
	for e := range logfmt.Decode(&wire, &report) {
		events = append(events, e)
	}
	if len(events) != 1 || report.Parsed != 1 || events[0].Kind != model.CombatantInfo || events[0].Info == nil {
		t.Fatalf("decode failed: %+v", report)
	}
	if !reflect.DeepEqual(events[0].Raw, raw) {
		t.Fatal("top-level raw shape drift")
	}
	return *events[0].Info
}
func TestGearDecodedObservedSyntheticShapes(t *testing.T) {
	for _, shape := range gearShapes {
		t.Run(shape.name, func(t *testing.T) {
			c := gearShapeCombatant(t, shape)
			got, err := (GearExtra{}).Write(Night{Players: []model.Actor{{ID: c.PlayerID, Name: "Synthetic-Gear"}}}, []model.Fight{{ID: "start:1", Combatants: []model.Combatant{c}}})
			if err != nil {
				t.Fatal(err)
			}
			row := got[0].Value["players"].([]any)[0].(map[string]any)
			if row["stats"] != nil {
				t.Fatal("unverified stats published")
			}
			gear := row["gear"].([]any)
			if len(gear) != 19 {
				t.Fatal("gear lost")
			}
			for i, v := range gear {
				want := map[string]any{"slot": i, "itemId": int64(810001 + i), "itemLevel": int64(51 + i), "enchant": nil, "tempEnchant": nil, "equipSlot": i, "enchantId": int64(0)}
				for _, triple := range shape.triples {
					if triple == i {
						want["enchantId"], want["tempEnchantId"] = int64(6101+i), int64(6201+i)
					}
				}
				if !reflect.DeepEqual(v, want) {
					t.Fatalf("gear position %d = %#v", i, v)
				}
			}
			talents := row["talents"].([]any)
			if len(talents) != shape.talents {
				t.Fatal("talents lost")
			}
			for i, v := range talents {
				if !reflect.DeepEqual(v, []any{int64(910001 + i), int64(920001 + i), int64(i%5 + 1)}) {
					t.Fatal("talent tuple changed")
				}
			}
		})
	}
}
