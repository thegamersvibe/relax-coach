package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestGearLevelAdditionTalentOnlyAndSameFightReversion(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	first := model.Combatant{PlayerID: p.ID, Gear: []model.GearSlot{{ItemID: 7, ItemLevel: 9}, {}}}
	level := first
	// Keep two recorded positions: changes may not outgrow the first list.
	level.Gear = []model.GearSlot{{ItemID: 7, ItemLevel: 10}, {}}
	added := level
	added.Gear = []model.GearSlot{{ItemID: 7, ItemLevel: 10}, {ItemID: 8, ItemLevel: 11}}
	talent := added
	talent.Talents = [][3]int64{{-maxSafe, 0, maxSafe}}
	got, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{
		{ID: "start:1", Combatants: []model.Combatant{first, level, first}},
		{ID: "start:2", Combatants: []model.Combatant{level, added}},
		{ID: "start:3", Combatants: []model.Combatant{talent}},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := got[0].Value["players"].([]any)[0].(map[string]any)
	want := []any{
		map[string]any{"fightId": "start:1", "slots": []any{0}, "talentsChanged": false},
		map[string]any{"fightId": "start:2", "slots": []any{0, 1}, "talentsChanged": false},
		map[string]any{"fightId": "start:3", "slots": []any{}, "talentsChanged": true},
	}
	if !reflect.DeepEqual(row["changes"], want) {
		t.Fatalf("changes = %#v", row["changes"])
	}
	if row["fromFight"] != "start:1" || row["talents"] != nil {
		t.Fatal("first snapshot changed")
	}
}

func TestGearRegistryBudgetsRefuseAtomically(t *testing.T) {
	in, pack := gearSmallPack(t)
	extra := pack.Parts[len(pack.Parts)-1]
	writer := registeredExtra{kind: "gear", writer: GearExtra{}}
	exact := limits
	exact.ExtraJSONBytes = len(extra.JSON)
	exact.Format2Bytes = pack.Manifest.TotalBytes
	exact.MaxExtras = 1
	exact.MaxObjects = len(pack.Parts)
	if got, err := encode(in, exact, writer); err != nil || !reflect.DeepEqual(got, pack) {
		t.Fatal("exact budget refused", err)
	}
	for _, name := range []string{"raw", "gzip", "extras", "objects"} {
		t.Run(name, func(t *testing.T) {
			cap := exact
			switch name {
			case "raw":
				cap.ExtraJSONBytes--
			case "gzip":
				cap.Format2Bytes--
			case "extras":
				cap.MaxExtras--
			case "objects":
				cap.MaxObjects--
			}
			// extras.go rolls back a failing batch: an over-budget gear batch
			// is dropped whole and the base pack is still returned.
			got, err := encode(in, cap, writer)
			assertExtraDropped(t, in, got, err)
		})
	}
	// Header flags never override actual retained snapshots.
	in.AdvancedLogging = false
	pack, err := encode(in, limits, writer)
	if err != nil || len(pack.Manifest.Extras) != 1 {
		t.Fatal("header hid recorded gear", err)
	}
	// An invalid later item is dropped, without losing the gear extra or base.
	in.Result.Fights[1].Combatants[0].Gear[0].ItemLevel = -1
	got, err := encode(in, limits, writer)
	if err != nil || len(got.Manifest.Extras) != 1 || len(got.Parts) != len(pack.Parts) {
		t.Fatal("invalid later item lost pack or gear extra", err)
	}
	for i := 0; i < len(pack.Parts)-1; i++ {
		if !reflect.DeepEqual(got.Parts[i], pack.Parts[i]) {
			t.Fatal("invalid later item changed base part")
		}
	}
}
