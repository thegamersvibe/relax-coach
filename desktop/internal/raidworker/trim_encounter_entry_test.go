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
	if bytes.Contains(raw, []byte(`ZONE_CHANGE,2981,`)) {
		zoneIn = []byte(`ZONE_CHANGE,2981,"Synthetic Hall",1`)
	}
	if bytes.Count(raw, zoneIn) != 2 {
		t.Fatal("fixture: want the opening zone-in and one return")
	}
	at := bytes.LastIndex(raw, zoneIn)
	start := bytes.LastIndexByte(raw[:at], '\n') + 1
	end := at + bytes.IndexByte(raw[at:], '\n') + 1
	return append(append([]byte{}, raw[:start]...), raw[end:]...)
}

// raw with the synthetic instance 555 renamed 2981, which instances.json
// lists: a boss pull alone opens a new run only for a listed instance.
func listedHall(t *testing.T, raw []byte) []byte {
	t.Helper()
	zones, pulls := bytes.Count(raw, []byte(`ZONE_CHANGE,555,`)), bytes.Count(raw, []byte(",40,555\r\n"))
	out := bytes.ReplaceAll(raw, []byte(`ZONE_CHANGE,555,`), []byte(`ZONE_CHANGE,2981,`))
	out = bytes.ReplaceAll(out, []byte(",40,555\r\n"), []byte(",40,2981\r\n"))
	if pulls == 0 || bytes.Count(out, []byte(`ZONE_CHANGE,2981,`)) != zones || bytes.Count(out, []byte(",40,2981\r\n")) != pulls || bytes.Contains(out, []byte(",555")) {
		t.Fatal("fixture: instance 555 not fully renamed")
	}
	return out
}

// A pull that enters a listed instance by its encounter alone: the source
// reads the same runs and nights as with the zone-in, the outdoor encounter
// in the gap still enters no run, and each run's trimmed copy reads back as
// the source night. For the unlisted instance 555 only the return within
// the gap rejoins; a pull after the gap opens no second run.
func TestEncounterEntryRunsAndTrims(t *testing.T) {
	for _, exits := range []struct {
		name string
		log  func(*testing.T, zoneExitEnding) []byte
	}{{"legacy_zero", zoneExitLog}, {"open_world_map", outdoorMapExitLog}} {
		for _, listed := range []bool{true, false} {
			for _, tc := range []struct {
				name   string
				ending zoneExitEnding
				runs   int
			}{
				{"second_run", exitThenSecondRun, 2},
				{"outdoor_boss_then_second_run", exitThenOutdoorBossThenSecondRun, 2},
				{"return_within_gap", exitCancelledByReentry, 1},
			} {
				t.Run(exits.name+"/"+map[bool]string{true: "listed", false: "unlisted"}[listed]+"/"+tc.name, func(t *testing.T) {
					zoned := exits.log(t, tc.ending)
					if listed {
						zoned = listedHall(t, zoned)
					}
					raw := withoutReturnZone(t, zoned)
					runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
					wantRuns := tc.runs
					if !listed {
						wantRuns = 1
					}
					if err != nil || len(runs) != wantRuns {
						t.Fatalf("runs=%d want=%d err=%v", len(runs), wantRuns, err)
					}
					want, err := Analyze(context.Background(), bytes.NewReader(zoned), rules(t))
					if err != nil || len(want) != tc.runs {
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
}
