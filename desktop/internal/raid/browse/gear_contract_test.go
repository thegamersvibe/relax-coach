package browse

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func testGearJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// testGearInputJSON snapshots every data field of Input. JSON cannot encode the
// LoadFight replay callback, so the callers here keep it nil and it is skipped.
func testGearInputJSON(t *testing.T, in Input) []byte {
	t.Helper()
	v, fields := reflect.ValueOf(in), map[string]any{}
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).Kind() == reflect.Func {
			if !v.Field(i).IsNil() {
				t.Fatal("input callback cannot be compared")
			}
			continue
		}
		fields[v.Type().Field(i).Name] = v.Field(i).Interface()
	}
	return testGearJSON(t, fields)
}

func TestGearAbsentPreservesBasePack(t *testing.T) {
	in := sample(t)
	plain, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var r Registry
	if err := r.Register(GearExtra{}); err != nil {
		t.Fatal(err)
	}
	got, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, plain) || got.Manifest.FormatVersion != 2 || len(got.Manifest.Extras) != 0 {
		t.Fatal("absent combatants changed base pack")
	}
}
func TestGearRejectsInvalidPublishedNumbers(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	for _, c := range []model.Combatant{
		{PlayerID: p.ID, Talents: [][3]int64{{0, maxSafe + 1, 0}}},
		{PlayerID: p.ID, Talents: [][3]int64{{-maxSafe - 1, 0, 0}}},
	} {
		// Include a valid first snapshot: refusing a bad later snapshot must not return a partial object.
		got, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{{ID: "start:1", Combatants: []model.Combatant{{PlayerID: p.ID}, c}}})
		if err == nil || got != nil {
			t.Fatalf("invalid value accepted: %#v", c)
		}
	}
}

func TestGearDropsOutOfRangeItemsOnly(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	for _, bad := range []model.GearSlot{
		{ItemID: -1}, {ItemLevel: -1}, {ItemID: 1000001}, {ItemLevel: 1001},
		{ItemID: maxSafe + 1}, {ItemLevel: maxSafe + 1},
	} {
		valid := []model.GearSlot{{}, {ItemID: 1000000, ItemLevel: 1000}, {ItemID: 7, ItemLevel: 9}}
		c := model.Combatant{PlayerID: p.ID, Gear: []model.GearSlot{bad, valid[0], bad, valid[1], valid[2]}}
		for _, later := range []bool{false, true} {
			combatants := []model.Combatant{c}
			if later {
				combatants = append([]model.Combatant{{PlayerID: p.ID, Gear: valid}}, combatants...)
			}
			out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{{ID: "start:1", Combatants: combatants}})
			if err != nil || len(out) != 1 {
				t.Fatalf("invalid item refused whole snapshot: %v", err)
			}
			row := out[0].Value["players"].([]any)[0].(map[string]any)
			want := gearFirst(0, "start:1", model.Combatant{Gear: valid})
			if !reflect.DeepEqual(row["gear"], want["gear"]) || len(row["changes"].([]any)) != 0 {
				t.Fatal("invalid items lost valid neighbors or changed an identical retained projection")
			}
		}
	}
}

func TestGearPartialRosterEmptySnapshotAndPositionRemoval(t *testing.T) {
	a, b := mt.Player("Synthetic-A"), mt.Player("Synthetic-B")
	c := model.Combatant{PlayerID: b.ID, Gear: []model.GearSlot{{ItemID: 1}, {ItemID: 2}}}
	empty := model.Combatant{PlayerID: b.ID}
	got, err := (GearExtra{}).Write(Night{Players: []model.Actor{a, b}}, []model.Fight{
		{ID: "start:1", Combatants: []model.Combatant{{PlayerID: "not-in-roster"}, c, empty}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := got[0].Value["players"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["player"] != 1 {
		t.Fatal("roster index or missing subject fabricated")
	}
	changes := rows[0].(map[string]any)["changes"]
	want := []any{map[string]any{"fightId": "start:1", "slots": []any{0, 1}, "talentsChanged": false}}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("removal = %#v", changes)
	}
	got, err = (GearExtra{}).Write(Night{Players: []model.Actor{b}}, []model.Fight{{ID: "start:2", Combatants: []model.Combatant{empty}}})
	if err != nil || len(got) != 1 {
		t.Fatal("present-empty snapshot confused with missing")
	}
	row := got[0].Value["players"].([]any)[0].(map[string]any)
	if row["talents"] != nil || len(row["gear"].([]any)) != 0 {
		t.Fatal("empty snapshot changed")
	}
}
func gearSmallPack(t *testing.T) (Input, Pack) {
	t.Helper()
	in := sample(t)
	c := gearShapeCombatant(t, gearShapes[2])
	c.PlayerID = in.Result.Roster[0].ID
	in.Result.Fights[0].Combatants = []model.Combatant{c}
	later := in.Result.Fights[0]
	later.ID = "start:1"
	later.Boss = false
	later.Partial = true
	later.StartMs = 21000
	later.EndMs = 31000
	later.Events = []model.Event{mt.At(22000).Src(in.Result.Roster[0]).Dst(mt.Creature("Synthetic-Foe", 42)).Damage(1, -1).Build()}
	changed := c
	changed.Gear = append([]model.GearSlot(nil), c.Gear...)
	changed.Gear[1].ItemID = 810099
	changed.Talents = append([][3]int64(nil), c.Talents...)
	changed.Talents[0][2]++
	later.Combatants = []model.Combatant{changed}
	in.Result.Fights = append(in.Result.Fights, later)
	rebind(t, &in)
	var r Registry
	if err := r.Register(GearExtra{}); err != nil {
		t.Fatal(err)
	}
	pack, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	return in, pack
}
func TestGearGoldenAndReadOnlyConcurrentEncoding(t *testing.T) {
	in, pack := gearSmallPack(t)
	part := pack.Parts[len(pack.Parts)-1]
	path := "testdata/gear.golden.json"
	if os.Getenv("GEAR_WRITE_GOLDEN") == "1" {
		if err := os.WriteFile(path, part.JSON, 0600); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(golden, part.JSON) {
		t.Fatal("gear golden drift")
	}
	plain, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range plain.Parts {
		if !reflect.DeepEqual(p, pack.Parts[i]) {
			t.Fatal("base part changed")
		}
	}
	if pack.Manifest.FormatVersion != 2 || len(pack.Manifest.Extras) != 1 || pack.Manifest.Extras[0].FightID != nil || pack.Manifest.Extras[0].Seq != 0 {
		t.Fatal("descriptor changed")
	}
	// Compare every input byte and output byte across concurrent calls.
	before := testGearInputJSON(t, in)
	var r Registry
	if err := r.Register(GearExtra{}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := r.Encode(in)
			if err != nil || !reflect.DeepEqual(got, pack) {
				t.Error("concurrent encoding changed output")
			}
		}()
	}
	wg.Wait()
	if !bytes.Equal(before, testGearInputJSON(t, in)) {
		t.Fatal("writer mutated borrowed input")
	}
	if t.Failed() {
		return
	}
	// Export only after every assertion passed; a failed mutation cannot replace fixtures.
	if output := os.Getenv("GEAR_PACK_OUT"); output != "" {
		exportPack(t, output, pack)
	}
	if output := os.Getenv("GEAR_FIXTURE_OUT"); output != "" {
		if err := os.WriteFile(output, part.JSON, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
