package browse

import (
	"bytes"
	"fmt"
	"log"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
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
						for i := range c.Talents {
							c.Talents[i] = [3]int64{int64(i), 1, 2}
						}
					case "gear":
						c.Gear = make([]model.GearSlot, count)
						for i := range c.Gear {
							c.Gear[i].ItemID = int64(i + 1)
						}
					case "itemId":
						c.Gear[0].ItemID = int64(count)
					case "itemLevel":
						c.Gear[0].ItemLevel = int64(count)
					}
					// Independent expected projection: keep earliest entries, drop invalid items.
					want := c
					if count > tc.cap {
						switch tc.field {
						case "talents":
							want.Talents = c.Talents[:200]
						case "gear":
							want.Gear = c.Gear[:40]
						default:
							want.Gear = nil
						}
					}
					f := model.Fight{ID: "start:1", Combatants: []model.Combatant{c}}
					if later {
						first := c
						first.Talents = nil
						first.Gear = make([]model.GearSlot, 40)
						f.Combatants = append([]model.Combatant{first}, f.Combatants...)
						want = first
					}
					before := testGearJSON(t, f)
					var logs bytes.Buffer
					old := log.Writer()
					log.SetOutput(&logs)
					defer log.SetOutput(old)
					out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{f})
					if err != nil || len(out) != 1 {
						t.Fatalf("snapshot lost instead of clipped: %v", err)
					}
					row := out[0].Value["players"].([]any)[0].(map[string]any)
					first := gearFirst(0, f.ID, want)
					if !reflect.DeepEqual(row["gear"], first["gear"]) || !reflect.DeepEqual(row["talents"], first["talents"]) {
						t.Fatal("clipping did not retain the first valid entries")
					}
					if !bytes.Equal(before, testGearJSON(t, f)) {
						t.Fatal("clipping mutated borrowed snapshot")
					}
					if flag, ok := out[0].Value["truncated"]; ok != (count > tc.cap) || (ok && flag != true) {
						t.Fatalf("truncated = %v (present %t), want true only when clipped", flag, ok)
					}
					if clipped := strings.Count(logs.String(), "gear extra clipped"); (count > tc.cap && clipped != 1) || (count == tc.cap && clipped != 0) {
						t.Fatalf("clipping diagnostic count = %d", clipped)
					}
				})
			}
		}
	}
}

func TestGearChangedSlotCountUsesFirstList(t *testing.T) {
	p := mt.Player("Synthetic gear")
	for _, size := range []int{0, 1, 17, 18, 40} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			first := model.Combatant{PlayerID: p.ID, Gear: make([]model.GearSlot, size)}
			later := model.Combatant{PlayerID: p.ID, Gear: make([]model.GearSlot, 18)}
			for i := range later.Gear {
				later.Gear[i].ItemID = int64(i + 1)
			}
			out, err := (GearExtra{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{{ID: "start:1", Combatants: []model.Combatant{first, later}}})
			if err != nil || len(out) != 1 {
				t.Fatalf("longer later list lost extra: %v", err)
			}
			row := out[0].Value["players"].([]any)[0].(map[string]any)
			changes := row["changes"].([]any)
			if size == 0 {
				if len(changes) != 0 {
					t.Fatal("empty clipped change must not be published")
				}
				return
			}
			wantSlots := []any{}
			for i := 0; i < size; i++ {
				wantSlots = append(wantSlots, i)
			}
			want := []any{map[string]any{"fightId": "start:1", "slots": wantSlots, "talentsChanged": false}}
			if !reflect.DeepEqual(changes, want) {
				t.Fatalf("first snapshot positions not retained: %#v", changes)
			}
		})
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

// A dropped gear extra logs only the fixed kind line, never the writer's error
// text (which may echo provider or log input), and leaves the base pack intact.
func TestGearWriterFailureLogsOnlyPayloadFreeLine(t *testing.T) {
	const detail = "Synthetic raw detail 7341"
	for _, tc := range []struct {
		name   string
		writer Extra
		bad    bool
		hidden string
	}{
		{"synthetic-error", extraFunc{kind: "gear", write: func(Night, []model.Fight) ([]ExtraObject, error) {
			return []ExtraObject{{Value: map[string]any{"kind": "gear", "players": []any{}}}}, fmt.Errorf("provider said %s", detail)
		}}, false, detail},
		{"real-writer-error", GearExtra{}, true, "invalid gear talent value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			if tc.bad {
				in.Result.Fights[0].Combatants = []model.Combatant{{PlayerID: in.Result.Roster[0].ID, Talents: [][3]int64{{maxSafe + 1, 0, 0}}}}
			}
			base, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tc.writer.Write(Night{Players: in.Result.Roster}, in.Result.Fights); err == nil || !strings.Contains(err.Error(), tc.hidden) {
				t.Fatalf("writer error %v does not carry the probed text", err)
			}
			var r Registry
			if err := r.Register(tc.writer); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			oldOut, oldFlags := log.Writer(), log.Flags()
			log.SetOutput(&logs)
			log.SetFlags(0)
			defer func() { log.SetOutput(oldOut); log.SetFlags(oldFlags) }()
			pack, err := r.Encode(in)
			if err != nil || !reflect.DeepEqual(pack, base) {
				t.Fatalf("dropped gear extra changed the base pack: %v", err)
			}
			if got := logs.String(); got != "browse: gear extra omitted after writer failure\n" || strings.Contains(got, tc.hidden) {
				t.Fatalf("writer failure log = %q, want only the payload-free line", got)
			}
		})
	}
}
