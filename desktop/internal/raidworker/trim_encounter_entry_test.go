package raidworker

import (
	"bytes"
	"context"
	"testing"
)

// raw without its last zone-in to the instance: the return is written only
// by the next boss pull's ENCOUNTER_START, as some logs do.
func withoutReturnZone(t *testing.T, raw []byte) []byte {
	t.Helper()
	zoneIn := []byte(`ZONE_CHANGE,555,"Synthetic Hall",1`)
	if bytes.Count(raw, zoneIn) != 2 {
		t.Fatal("fixture: want the opening zone-in and one return")
	}
	at := bytes.LastIndex(raw, zoneIn)
	start := bytes.LastIndexByte(raw[:at], '\n') + 1
	end := at + bytes.IndexByte(raw[at:], '\n') + 1
	return append(append([]byte{}, raw[:start]...), raw[end:]...)
}

// A pull that enters the instance by its encounter alone: the source reads
// the same runs and nights as with the zone-in, the outdoor encounter in
// the gap still enters no run, and each run's trimmed copy reads back as the
// source night.
func TestEncounterEntryRunsAndTrims(t *testing.T) {
	for _, exits := range []struct {
		name string
		log  func(*testing.T, zoneExitEnding) []byte
	}{{"legacy_zero", zoneExitLog}, {"open_world_map", outdoorMapExitLog}} {
		for _, tc := range []struct {
			name   string
			ending zoneExitEnding
			runs   int
		}{
			{"second_run", exitThenSecondRun, 2},
			{"outdoor_boss_then_second_run", exitThenOutdoorBossThenSecondRun, 2},
			{"return_within_gap", exitCancelledByReentry, 1},
		} {
			t.Run(exits.name+"/"+tc.name, func(t *testing.T) {
				zoned := exits.log(t, tc.ending)
				raw := withoutReturnZone(t, zoned)
				runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
				if err != nil || len(runs) != tc.runs {
					t.Fatalf("runs=%d want=%d err=%v", len(runs), tc.runs, err)
				}
				want, err := Analyze(context.Background(), bytes.NewReader(zoned), rules(t))
				if err != nil || len(want) != len(runs) {
					t.Fatalf("zone-in runs=%d err=%v", len(want), err)
				}
				for i, run := range runs {
					if run.Bosses != want[i].Bosses || run.NightID != want[i].NightID || bytes.Contains(run.Night.Bytes, []byte(outdoorBoss)) {
						t.Fatalf("run %d differs from the zone-in reading", i)
					}
					_, reparsed := trimAndReparse(t, raw, run)
					if err := trimmedNightEquivalent(run, reparsed); err != nil {
						t.Fatalf("run %d: %v (trimmed copy parses as %d runs)", i, err, len(reparsed))
					}
					assertWholeNightEqual(t, run, reparsed[0])
				}
			})
		}
	}
}
