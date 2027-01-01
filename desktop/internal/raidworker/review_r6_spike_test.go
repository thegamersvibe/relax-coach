package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"testing"
	"time"
)

// spikeAfterEndLog is tailDeathLog with its final swing and player death
// moved an hour late, after the boss's END (a clock-spiked burst), and its
// zone exit stamped at exitMs after the log's first line.
func spikeAfterEndLog(t *testing.T, damage bool, exitMs int64) []byte {
	t.Helper()
	var raw, swing, death, end, exit []byte
	for _, l := range bytes.SplitAfter(tailDeathLog(t, damage), []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
			end = l
		case bytes.Contains(l, []byte("19:01:01.500")):
			swing = l
		case bytes.Contains(l, []byte(" UNIT_DIED,")):
			death = l
		case bytes.Contains(l, []byte("Synthetic Town")):
			exit = shiftedLog(t, l, time.Duration(exitMs-400000)*time.Millisecond)
		default:
			raw = append(raw, l...)
		}
	}
	return bytes.Join([][]byte{raw, end, shiftedLog(t, swing, time.Hour), shiftedLog(t, death, time.Hour), exit}, nil)
}

// The worker publishes no death from a clock-spiked burst after the boss's
// END: the death after the run's end refuses the night, and the same burst
// without it is published, wherever the zone exit is stamped: 1 ms or 10,001 ms before the END
// (the review repro, r6: the burst's death was published), at it, or after
// it. Trim guard, pack and uploaded draft all agree.
func TestSpikedBurstAfterEndNeverPublished(t *testing.T) {
	for _, exitMs := range []int64{50999, 60999, 61000, 61001, 400000} {
		t.Run(fmt.Sprint("exit=", exitMs), func(t *testing.T) {
			raw := spikeAfterEndLog(t, true, exitMs)
			refusedForDeaths(t, raw, rules(t), 0)
			raw = withoutLastDeath(t, raw)
			a, _, rr := qRun(t, raw)
			end, outside := qClock(t, raw)
			if g := trimmedNightEquivalent(a, rr); g != nil {
				t.Fatal(g)
			}
			f := newFakeSite(t, raw, withoutLastDeath(t, spikeAfterEndLog(t, false, exitMs)))
			s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
			starts, _, finishes := f.published()
			if err != nil || s.Merged != 1 || starts != 1 || finishes != 1 {
				t.Fatalf("worker merged=%d starts=%d finishes=%d err=%v", s.Merged, starts, finishes, err)
			}
			uploaded := qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
			source, pack := qDeaths(t, a.Night.Bytes), packDeaths(t, raw)
			if end != max(61000, exitMs) || outside != 0 || source != 0 || pack != 0 || uploaded != 0 {
				t.Fatalf("end=%d outside=%d source=%d pack=%d uploaded=%d want end at the END or the later exit and no death", end, outside, source, pack, uploaded)
			}
		})
	}
}
