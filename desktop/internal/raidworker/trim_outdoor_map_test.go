package raidworker

import (
	"bytes"
	"context"
	"testing"
)

// zoneExitLog with its exits written as newer logs write the open world: the
// map id (1) with difficulty 0 instead of instance 0.
func outdoorMapExitLog(t *testing.T, ending zoneExitEnding) []byte {
	t.Helper()
	raw := zoneExitLog(t, ending)
	for _, zone := range []string{firstExit, secondExit} {
		raw = bytes.ReplaceAll(raw, []byte(`ZONE_CHANGE,0,"`+zone+`",0`), []byte(`ZONE_CHANGE,1,"`+zone+`",0`))
	}
	if bytes.Contains(raw, []byte("ZONE_CHANGE,0,")) {
		t.Fatal("fixture: a legacy outside zone is left")
	}
	return raw
}

// A map-id exit ends or pauses the run like instance 0: the source reads the
// same runs, the outdoor encounter in the gap enters no run, and each run's
// trimmed copy reads back as the source night.
func TestOutdoorMapExitRunsAndTrims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending zoneExitEnding
		runs   int
	}{
		{"second_run", exitThenSecondRun, 2},
		{"outdoor_boss_then_second_run", exitThenOutdoorBossThenSecondRun, 2},
		{"return_within_gap", exitCancelledByReentry, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := outdoorMapExitLog(t, tc.ending)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != tc.runs {
				t.Fatalf("runs=%d want=%d err=%v", len(runs), tc.runs, err)
			}
			legacy, err := Analyze(context.Background(), bytes.NewReader(zoneExitLog(t, tc.ending)), rules(t))
			if err != nil || len(legacy) != len(runs) {
				t.Fatalf("legacy runs=%d err=%v", len(legacy), err)
			}
			for i, run := range runs {
				if run.Bosses != legacy[i].Bosses || run.NightID != legacy[i].NightID || bytes.Contains(run.Night.Bytes, []byte(outdoorBoss)) {
					t.Fatalf("run %d differs from the legacy-zone reading", i)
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
