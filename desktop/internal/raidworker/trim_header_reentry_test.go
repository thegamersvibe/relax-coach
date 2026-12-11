package raidworker

import (
	"bytes"
	"context"
	"testing"
)

// zoneExitLog with the first exit replaced by a new header at the same time,
// as a /reload or relog inside the instance writes it: the header, then the
// zone-in (within or after ReentryGapMs).
func headerReloadLog(t *testing.T, ending zoneExitEnding) []byte {
	t.Helper()
	raw := zoneExitLog(t, ending)
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	exit := zoneExitLine(t, raw, firstExit)
	stamp := exit[:bytes.Index(exit, []byte("  ZONE_CHANGE,"))]
	reload := append(append([]byte{}, stamp...), header[bytes.Index(header, []byte("  COMBAT_LOG_VERSION,")):]...)
	if bytes.Count(raw, exit) != 1 {
		t.Fatal("fixture: the exit line must be unique")
	}
	return bytes.Replace(raw, exit, reload, 1)
}

// A header inside the instance followed by its zone-in within the gap keeps
// one run; after the gap it still splits. Either way every run's trimmed
// copy reads back as the source night.
func TestHeaderReloadRunsAndTrims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending zoneExitEnding
		runs   int
	}{
		{"return_within_gap", exitCancelledByReentry, 1},
		{"return_after_gap", exitThenSecondRun, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := headerReloadLog(t, tc.ending)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != tc.runs {
				t.Fatalf("runs=%d want=%d err=%v", len(runs), tc.runs, err)
			}
			bosses := 0
			for i, run := range runs {
				bosses += int(run.Bosses)
				_, reparsed := trimAndReparse(t, raw, run)
				if err := trimmedNightEquivalent(run, reparsed); err != nil {
					t.Fatalf("run %d: %v (trimmed copy parses as %d runs)", i, err, len(reparsed))
				}
				assertWholeNightEqual(t, run, reparsed[0])
			}
			if bosses != 2 {
				t.Fatalf("bosses=%d", bosses)
			}
		})
	}
}
