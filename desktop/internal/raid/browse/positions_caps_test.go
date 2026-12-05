package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"strings"
	"testing"
)

func TestPositionsTrackCountCaps(t *testing.T) {
	for _, tc := range []struct {
		kind string
		cap  int
	}{{"pet", 200}, {"boss", 30}} {
		for _, count := range []int{tc.cap, tc.cap + 1} {
			t.Run(fmt.Sprintf("%s/%d", tc.kind, count), func(t *testing.T) {
				f := model.Fight{ID: "start:1"}
				for i := 0; i < count; i++ {
					id := fmt.Sprintf("Pet-synthetic-%d", i)
					if tc.kind == "boss" {
						id = fmt.Sprintf("Creature-synthetic-%d", i)
						f.BossUnits = append(f.BossUnits, id)
					}
					a := model.Actor{ID: id, Name: "Synthetic unit"}
					f.Events = append(f.Events, positionEvent(0, a, a, id, 100, 100))
				}
				out, err := (Positions{}).Write(Night{}, []model.Fight{f})
				if count == tc.cap {
					if err != nil || len(out) != 1 {
						t.Fatalf("at cap: %v", err)
					}
				} else if err == nil || len(out) != 0 || !strings.Contains(err.Error(), tc.kind) {
					t.Fatalf("over cap emitted %d objects: %v", len(out), err)
				}
			})
		}
	}
}

func TestPositionsSiteSnapshotIncludesCountProjection(t *testing.T) {
	snapshot := readSiteSnapshot(t)
	if _, ok := snapshot.Rules["positionsLimits"]; !ok {
		t.Fatal("site snapshot omits extra count projection")
	}
	checkSiteSchemaSnapshot(t)
}

func TestPositionsCountSchemaBoundaries(t *testing.T) {
	for key, cap := range map[string]int{"pets": 200, "bosses": 30} {
		value := object{"pets": 0, "bosses": 0}
		value[key] = cap
		if err := validateWire("positionsLimits", value); err != nil {
			t.Fatal(err)
		}
		value[key] = cap + 1
		if err := validateWire("positionsLimits", value); err == nil {
			t.Fatalf("%s over cap accepted", key)
		}
	}
}
