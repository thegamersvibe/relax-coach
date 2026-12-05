package browse

import (
	"bytes"
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestPositionsTrackCountCaps(t *testing.T) {
	for _, tc := range []struct {
		kind string
		cap  int
	}{{"pet", 200}, {"boss", 30}, {"enemy", 30}} {
		for _, count := range []int{tc.cap, tc.cap + 1} {
			t.Run(fmt.Sprintf("%s/%d", tc.kind, count), func(t *testing.T) {
				f := model.Fight{ID: "start:1"}
				for i := 0; i < count; i++ {
					id := fmt.Sprintf("Pet-synthetic-%03d", i)
					if tc.kind != "pet" {
						id = fmt.Sprintf("Creature-synthetic-%03d", i)
					}
					if tc.kind == "boss" {
						f.BossUnits = append(f.BossUnits, id)
					}
					a := model.Actor{ID: id, Name: fmt.Sprintf("Synthetic unit %03d", i)}
					at := int64(500)
					if i == 0 {
						at = 1000
					} // latest one-sample unit loses the tie
					f.Events = append(f.Events, positionEvent(at, a, a, id, 100, 100))
					if i == count-1 {
						f.Events = append(f.Events, positionEvent(1500, a, a, id, 200, 200))
					}
				}
				got, raw := readPositions(t, Night{}, f)
				if len(got.Tracks) != tc.cap || got.Truncated != (count > tc.cap) {
					t.Fatalf("retained=%d truncated=%v", len(got.Tracks), got.Truncated)
				}
				if count > tc.cap {
					for _, track := range got.Tracks {
						if *track.Name == "Synthetic unit 000" {
							t.Fatal("latest low-sample track displaced a more useful track")
						}
					}
				}
				_, again := readPositions(t, Night{}, f)
				if !bytes.Equal(raw, again) {
					t.Fatal("nondeterministic clipping")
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
	for key, cap := range map[string]int{"pets": 200, "bosses": 30, "enemies": 30, "deaths": 2000, "steps": 1048576, "points": 1048576} {
		value := object{"pets": 0, "bosses": 0, "enemies": 0, "deaths": 0, "steps": 1, "points": 0}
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
