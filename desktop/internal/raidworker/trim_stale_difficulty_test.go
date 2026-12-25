package raidworker

import (
	"bytes"
	"context"
	"testing"
)

// The zone-exit fixture with its exits on open-world map 1, written with the
// given difficulty (1 is the raid's own).
func map1ExitLog(t *testing.T, ending zoneExitEnding, difficulty string) []byte {
	t.Helper()
	raw := zoneExitLog(t, ending)
	for _, zone := range []string{firstExit, secondExit} {
		raw = bytes.ReplaceAll(raw, []byte(`ZONE_CHANGE,0,"`+zone+`",0`), []byte(`ZONE_CHANGE,1,"`+zone+`",`+difficulty))
	}
	if bytes.Contains(raw, []byte("ZONE_CHANGE,0,")) || !bytes.Contains(raw, []byte(`ZONE_CHANGE,1,"`+firstExit+`",`+difficulty)) {
		t.Fatal("fixture: rewrite missed a line")
	}
	return raw
}

// An exit that keeps the raid's difficulty reads as the difficulty-0 exit:
// the same runs and night ids, and every trimmed copy reads back as its night.
func TestTrimStaleDifficultyExit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending zoneExitEnding
		runs   int
	}{
		{"return_within_gap", exitCancelledByReentry, 1},
		{"second_run", exitThenSecondRun, 2},
		{"outdoor_boss_then_second_run", exitThenOutdoorBossThenSecondRun, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := func(difficulty string) ([]byte, []Analysis) {
				raw := map1ExitLog(t, tc.ending, difficulty)
				runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
				if err != nil || len(runs) != tc.runs {
					t.Fatalf("difficulty %s: runs=%d want=%d err=%v", difficulty, len(runs), tc.runs, err)
				}
				return raw, runs
			}
			_, plain := read("0")
			raw, runs := read("1")
			for i, run := range runs {
				if run.NightID != plain[i].NightID || run.Bosses != plain[i].Bosses || bytes.Contains(run.Night.Bytes, []byte(outdoorBoss)) {
					t.Fatalf("run %d differs from the difficulty-0 reading", i)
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
