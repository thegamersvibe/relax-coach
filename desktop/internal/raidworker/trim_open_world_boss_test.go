package raidworker

import (
	"bytes"
	"context"
	"testing"
)

// zoneExitLog's outdoor boss naming map id 1 (instead of 0), a map the log
// has shown as the open world before the pull. It enters no night, and the
// source reads the same runs as the instance-0 boss.
func TestOutdoorBossOnOpenWorldMapRunsAndTrims(t *testing.T) {
	named := func(t *testing.T, raw []byte) []byte {
		t.Helper()
		start := []byte(`ENCOUNTER_START,700009,"` + outdoorBoss + `",1,40,0`)
		if bytes.Count(raw, start) != 1 {
			t.Fatal("fixture: want one outdoor boss pull naming instance 0")
		}
		return bytes.Replace(raw, start, []byte(`ENCOUNTER_START,700009,"`+outdoorBoss+`",1,40,1`), 1)
	}
	// A map-1 open-world line right after the legacy exit, at its time.
	mapAfterExit := func(t *testing.T, raw []byte) []byte {
		t.Helper()
		exit := zoneExitLine(t, raw, firstExit)
		seen := bytes.Replace(exit, []byte(`ZONE_CHANGE,0,"`+firstExit+`",0`), []byte(`ZONE_CHANGE,1,"Synthetic Fields",0`), 1)
		if bytes.Equal(seen, exit) || bytes.Count(raw, exit) != 1 {
			t.Fatal("fixture: want one legacy first exit")
		}
		return bytes.Replace(raw, exit, append(append([]byte{}, exit...), seen...), 1)
	}
	for _, tc := range []struct {
		name string
		log  func(*testing.T) []byte
	}{
		{"legacy_exit_then_map_1", func(t *testing.T) []byte {
			return named(t, mapAfterExit(t, zoneExitLog(t, exitThenOutdoorBossThenSecondRun)))
		}},
		{"map_1_exit", func(t *testing.T) []byte {
			return named(t, outdoorMapExitLog(t, exitThenOutdoorBossThenSecondRun))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := tc.log(t)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 2 {
				t.Fatalf("runs=%d want 2 err=%v", len(runs), err)
			}
			legacy, err := Analyze(context.Background(), bytes.NewReader(zoneExitLog(t, exitThenOutdoorBossThenSecondRun)), rules(t))
			if err != nil || len(legacy) != 2 {
				t.Fatalf("legacy runs=%d err=%v", len(legacy), err)
			}
			for i, run := range runs {
				if run.Bosses != 1 || run.Bosses != legacy[i].Bosses || run.NightID != legacy[i].NightID || bytes.Contains(run.Night.Bytes, []byte(outdoorBoss)) {
					t.Fatalf("run %d differs from the instance-0 reading or holds the outdoor boss", i)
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
