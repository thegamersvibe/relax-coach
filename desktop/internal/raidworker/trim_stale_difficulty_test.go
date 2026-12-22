package raidworker

import (
	"bytes"
	"context"
	"testing"
)

// The zone-exit fixture in a listed raid, its exits on open-world map 1 with
// the given difficulty (1 is the raid's own).
func listedRaidExitLog(t *testing.T, ending zoneExitEnding, difficulty string) []byte {
	t.Helper()
	raw := bytes.ReplaceAll(zoneExitLog(t, ending), []byte("ZONE_CHANGE,555,"), []byte("ZONE_CHANGE,3052,"))
	raw = bytes.ReplaceAll(raw, []byte(`"Practice Keeper",1,40,555`), []byte(`"Practice Keeper",1,40,3052`))
	for _, zone := range []string{firstExit, secondExit} {
		raw = bytes.ReplaceAll(raw, []byte(`ZONE_CHANGE,0,"`+zone+`",0`), []byte(`ZONE_CHANGE,1,"`+zone+`",`+difficulty))
	}
	if bytes.Contains(raw, []byte(",555")) || bytes.Contains(raw, []byte("ZONE_CHANGE,0,")) || !bytes.Contains(raw, []byte(`ZONE_CHANGE,1,"`+firstExit+`",`+difficulty)) {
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
		pullIn bool // the second run is entered by its pull, no zone line
	}{
		{"return_within_gap", exitCancelledByReentry, 1, false},
		{"second_run", exitThenSecondRun, 2, false},
		{"outdoor_boss_then_second_run", exitThenOutdoorBossThenSecondRun, 2, false},
		{"pull_entered_then_stale_exit", exitThenOutdoorBossThenSecondRun, 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := func(difficulty string) ([]byte, []Analysis) {
				raw := listedRaidExitLog(t, tc.ending, difficulty)
				if tc.pullIn {
					raw = pullEnteredLog(t, raw)
				}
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

// pullEnteredLog drops the second run's zone-in (its pull enters the raid),
// appends the log's lines after the first exit again, a day later, and has
// both later exits name another map than the first one did.
func pullEnteredLog(t *testing.T, raw []byte) []byte {
	t.Helper()
	zoneIn := []byte(`ZONE_CHANGE,3052,"Synthetic Hall",1`)
	exit := zoneExitLine(t, raw, firstExit)
	cut := bytes.Index(raw, exit) + len(exit)
	var tail []byte
	for _, l := range bytes.SplitAfter(raw[cut:], []byte{'\n'}) {
		if !bytes.Contains(l, zoneIn) {
			tail = append(tail, l...)
		}
	}
	if len(tail) == len(raw)-cut {
		t.Fatal("fixture: no zone-in after the first exit")
	}
	for _, l := range bytes.SplitAfter(tail, []byte{'\n'}) {
		if len(l) > 0 && !bytes.HasPrefix(l, []byte("1/2/2026")) && !bytes.HasPrefix(l, []byte("1/3/2026")) {
			t.Fatalf("fixture: unexpected date in %q", l[:20])
		}
	}
	later := bytes.ReplaceAll(bytes.ReplaceAll(tail, []byte("1/3/2026"), []byte("1/4/2026")), []byte("1/2/2026"), []byte("1/3/2026"))
	// Its own boss: a repeated boss id is numbered across the whole source.
	later = bytes.ReplaceAll(later, []byte(",700002,"), []byte(",700003,"))
	raw = append(append(append([]byte{}, raw[:cut]...), tail...), later...)
	return bytes.ReplaceAll(raw, []byte(`ZONE_CHANGE,1,"`+secondExit), []byte(`ZONE_CHANGE,9,"`+secondExit))
}

// The exit line written again while outside changes nothing: the same runs,
// every trimmed copy reads back as its night, and the copies of the later runs
// skip the repeat with the rest of the outside gap.
func TestTrimRepeatedStaleExit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending zoneExitEnding
		runs   int
		pullIn bool // the later runs are entered by their pull, no zone line
	}{
		{"return_within_gap", exitCancelledByReentry, 1, false},
		{"second_run", exitThenSecondRun, 2, false},
		{"outdoor_boss_then_second_run", exitThenOutdoorBossThenSecondRun, 2, false},
		{"pull_entered_later_runs", exitThenOutdoorBossThenSecondRun, 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			once := listedRaidExitLog(t, tc.ending, "1")
			if tc.pullIn {
				once = pullEnteredLog(t, once)
			}
			exit := zoneExitLine(t, once, firstExit)
			raw := bytes.Replace(once, exit, bytes.Repeat(exit, 3), 1)
			want, err := Analyze(context.Background(), bytes.NewReader(once), rules(t))
			if err != nil {
				t.Fatal(err)
			}
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != tc.runs || len(want) != tc.runs {
				t.Fatalf("runs=%d want=%d err=%v", len(runs), tc.runs, err)
			}
			for i, run := range runs {
				if run.NightID != want[i].NightID {
					t.Fatalf("run %d: the repeat changed the night identity", i)
				}
				trimmed, reparsed := trimAndReparse(t, raw, run)
				if err := trimmedNightEquivalent(run, reparsed); err != nil {
					t.Fatalf("run %d: %v (trimmed copy parses as %d runs)", i, err, len(reparsed))
				}
				assertWholeNightEqual(t, run, reparsed[0])
				if i > 0 && bytes.Count(trimmed, exit) != 1 {
					t.Fatalf("run %d keeps %d exit lines, want its context line only", i, bytes.Count(trimmed, exit))
				}
			}
		})
	}
}
