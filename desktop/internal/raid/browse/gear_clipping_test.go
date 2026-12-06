package browse

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestGearClippedPackReviewRegressions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		firstCount int
		badID      bool
		wantGear   int
		wantSlots  int
		truncated  bool
	}{
		{"empty-then-18", 0, false, 0, 0, true},
		{"17-then-18-all-differ", 17, false, 17, 17, true},
		{"item-id-above-limit", 18, true, 17, 17, true},
		{"18-then-18-all-differ", 18, false, 18, 18, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			id := in.Result.Roster[0].ID
			first := model.Combatant{PlayerID: id, Gear: make([]model.GearSlot, tc.firstCount)}
			if tc.badID {
				first.Gear[0].ItemID = 1000001
			}
			later := model.Combatant{PlayerID: id, Gear: make([]model.GearSlot, 18)}
			for i := range later.Gear {
				later.Gear[i].ItemID = int64(i + 1)
			}
			in.Result.Fights[0].Combatants = []model.Combatant{first, later}
			base, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			var registry Registry
			if err := registry.Register(GearExtra{}); err != nil {
				t.Fatal(err)
			}
			pack, err := registry.Encode(in)
			if err != nil || len(pack.Manifest.Extras) != 1 || len(pack.Parts) != len(base.Parts)+1 {
				t.Fatalf("clipping lost pack or gear extra: %v", err)
			}
			for i := range base.Parts {
				if !reflect.DeepEqual(base.Parts[i], pack.Parts[i]) {
					t.Fatal("clipping changed base bytes")
				}
			}
			var value struct {
				Players []struct {
					Gear    []any
					Changes []struct{ Slots []int }
				}
				Truncated *bool `json:"truncated"`
			}
			if err := json.Unmarshal(pack.Parts[len(pack.Parts)-1].JSON, &value); err != nil {
				t.Fatal(err)
			}
			if len(value.Players) != 1 || len(value.Players[0].Gear) != tc.wantGear {
				t.Fatal("wrong retained gear count")
			}
			if tc.truncated != (value.Truncated != nil) || (value.Truncated != nil && !*value.Truncated) {
				t.Fatalf("truncated = %v, want present=%t", value.Truncated, tc.truncated)
			}
			changes := value.Players[0].Changes
			if tc.wantSlots == 0 {
				if len(changes) != 0 {
					t.Fatal("empty change emitted")
				}
			} else {
				if len(changes) != 1 || len(changes[0].Slots) != tc.wantSlots {
					t.Fatal("wrong clipped change count")
				}
				for i, slot := range changes[0].Slots {
					if i != slot {
						t.Fatal("first snapshot slots not prioritized")
					}
				}
			}
			validateSnapshotPack(t, pack)
			if root := os.Getenv("BROWSE_SITE_ROOT"); root != "" {
				dir := t.TempDir()
				exportPack(t, dir, pack)
				out, err := exec.Command("node", "testdata/validate-site.mjs", root, dir, "gear").CombinedOutput()
				if err != nil {
					t.Fatalf("clipped gear site schema: %v\n%s", err, out)
				}
				if want := fmt.Sprintf("truncated=%t", tc.truncated); !strings.Contains(string(out), want) {
					t.Fatalf("live reader did not report %s:\n%s", want, out)
				}
				t.Log(string(out))
			} else {
				t.Log("live gear schema skipped: BROWSE_SITE_ROOT is unset")
			}
		})
	}
}

func TestGearClippingKeepsEarliestValidEntries(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	first := model.Combatant{PlayerID: p.ID, Gear: []model.GearSlot{{ItemID: -1}}, Talents: make([][3]int64, 201)}
	for i := 1; i <= 41; i++ {
		first.Gear = append(first.Gear, model.GearSlot{ItemID: int64(i)})
	}
	later := first
	later.Gear = append([]model.GearSlot(nil), first.Gear...)
	later.Gear[41].ItemID = 99
	later.Talents = append([][3]int64(nil), first.Talents...)
	later.Talents[200][0] = maxSafe + 1 // Discarded tails cannot reject the extra or create changes.
	out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{{ID: "start:1", Combatants: []model.Combatant{first, later}}})
	if err != nil || len(out) != 1 {
		t.Fatalf("discarded tail rejected extra: %v", err)
	}
	row := out[0].Value["players"].([]any)[0].(map[string]any)
	gear := row["gear"].([]any)
	if len(gear) != 40 || len(row["talents"].([]any)) != 200 || len(row["changes"].([]any)) != 0 {
		t.Fatal("invalid entries consumed capacity or discarded tail created changes")
	}
	for i, entry := range gear {
		g := entry.(map[string]any)
		if g["slot"] != i || g["itemId"] != int64(i+1) {
			t.Fatal("earliest valid entry order changed")
		}
	}
}

func TestGearClippedEmptySlotsRetainTalentChanges(t *testing.T) {
	p := mt.Player("Synthetic-Gear")
	first := model.Combatant{PlayerID: p.ID}
	later := model.Combatant{PlayerID: p.ID, Gear: []model.GearSlot{{ItemID: 1}}, Talents: [][3]int64{{1, 2, 3}}}
	out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{
		{ID: "start:1", Combatants: []model.Combatant{first}},
		{ID: "start:2", Combatants: []model.Combatant{later, first}},
		{ID: "start:3", Combatants: []model.Combatant{later}},
	})
	if err != nil || len(out) != 1 {
		t.Fatal("clipping lost talent changes", err)
	}
	changes := out[0].Value["players"].([]any)[0].(map[string]any)["changes"]
	want := []any{
		map[string]any{"fightId": "start:2", "slots": []any{}, "talentsChanged": true},
		map[string]any{"fightId": "start:3", "slots": []any{}, "talentsChanged": true},
	}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("talent changes/reversions lost: %#v", changes)
	}
}
