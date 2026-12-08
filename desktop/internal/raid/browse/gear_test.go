package browse

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestGearChangesTrackSuccessiveSnapshotsOncePerFight(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	first := model.Combatant{PlayerID: p.ID, Talents: [][3]int64{{910001, 920001, 3}}, Gear: []model.GearSlot{{ItemID: 810001, ItemLevel: 61}, {ItemID: 810002, ItemLevel: 62}}}
	changed := first
	changed.Gear = append([]model.GearSlot(nil), first.Gear...)
	changed.Gear[1].ItemID++
	talents := changed
	talents.Talents = [][3]int64{{910001, 920001, 4}}
	opaque := talents
	opaque.Stats = []int64{123}
	opaque.Raw = []string{"opaque"}
	opaque.Gear = append([]model.GearSlot(nil), talents.Gear...)
	opaque.Gear[0].Extra = []string{"unverified"}
	fights := []model.Fight{
		{ID: "start:1", Combatants: []model.Combatant{first}},
		{ID: "start:2", Combatants: []model.Combatant{changed, changed, talents}},
		{ID: "start:3", Combatants: []model.Combatant{opaque}},
		{ID: "start:4", Combatants: []model.Combatant{first}},
		{ID: "start:5", Combatants: []model.Combatant{talents}},
	}
	got, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, fights)
	if err != nil {
		t.Fatal(err)
	}
	row := got[0].Value["players"].([]any)[0].(map[string]any)
	want := []any{
		map[string]any{"fightId": "start:2", "slots": []any{1}, "talentsChanged": true},
		map[string]any{"fightId": "start:4", "slots": []any{1}, "talentsChanged": true},
		map[string]any{"fightId": "start:5", "slots": []any{1}, "talentsChanged": true},
	}
	if !reflect.DeepEqual(row["changes"], want) {
		t.Fatalf("changes = %#v, want %#v", row["changes"], want)
	}
	if row["gear"].([]any)[1].(map[string]any)["itemId"] != int64(810002) {
		t.Fatal("first snapshot overwritten")
	}
}

func TestGearFirstSnapshotMappedProjection(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	c := model.Combatant{PlayerID: p.ID, Stats: []int64{999}, Talents: [][3]int64{{910001, 920001, 3}}, Gear: []model.GearSlot{{ItemID: 810001, ItemLevel: 61, Extra: []string{"(6101,6201,6301)", "(64001)", "()"}}}}
	got, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{{ID: strings.Repeat("a", 64), Combatants: []model.Combatant{c}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []ExtraObject{{Value: map[string]any{"kind": "gear", "players": []any{map[string]any{
		"player": 0, "fromFight": strings.Repeat("a", 64), "stats": nil,
		"talents": []any{[]any{int64(910001), int64(920001), int64(3)}},
		"gear":    []any{map[string]any{"slot": 0, "itemId": int64(810001), "itemLevel": int64(61), "enchant": nil, "tempEnchant": nil, "enchantId": int64(6101), "tempEnchantId": int64(6201)}}, "changes": []any{},
	}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projection = %#v, want %#v", got, want)
	}
	if (GearExtra{}).Kind() != "gear" {
		t.Fatal("wrong extra kind")
	}
}
