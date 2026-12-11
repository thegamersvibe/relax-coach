package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"testing"
	"time"
)

// endAfterSpikeLog is tailDeathLog with its final swing and player death
// moved 2 s earlier (59,500 / 59,550 ms, inside the fight), two swings
// stamped 81,500 and 82,500 ms before the END at 61,000 ms, and its zone
// exit stamped at exitMs after the log's first line.
func endAfterSpikeLog(t *testing.T, damage bool, exitMs int64) []byte {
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
	late := shiftedLog(t, swing, 20*time.Second)
	return bytes.Join([][]byte{raw, shiftedLog(t, swing, -2*time.Second), shiftedLog(t, death, -2*time.Second), late, shiftedLog(t, late, time.Second), end, exit}, nil)
}

// The worker publishes the in-fight death however early the exit is
// stamped. Review finding (r6, item 3, also on main): with the exit at
// 50,999 ms the run ended there and the uploaded draft had no death.
func TestEndAfterSpikedLinesPublishesDeath(t *testing.T) {
	for _, exitMs := range []int64{50999, 60999, 61000, 61001, 400000} {
		t.Run(fmt.Sprint("exit=", exitMs), func(t *testing.T) {
			raw := endAfterSpikeLog(t, true, exitMs)
			a, _, rr := qRun(t, raw)
			end, outside := qClock(t, raw)
			if g := trimmedNightEquivalent(a, rr); g != nil {
				t.Fatal(g)
			}
			f := newFakeSite(t, raw, endAfterSpikeLog(t, false, exitMs))
			s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
			starts, _, finishes := f.published()
			if err != nil || s.Merged != 1 || starts != 1 || finishes != 1 {
				t.Fatalf("worker merged=%d starts=%d finishes=%d err=%v", s.Merged, starts, finishes, err)
			}
			uploaded := qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
			source, pack := qDeaths(t, a.Night.Bytes), packDeaths(t, raw)
			if end != max(61000, exitMs) || outside != 0 || source != 1 || pack != 1 || uploaded != 1 {
				t.Fatalf("end=%d outside=%d source=%d pack=%d uploaded=%d want the run to end at the END or the later exit with its death", end, outside, source, pack, uploaded)
			}
		})
	}
}
