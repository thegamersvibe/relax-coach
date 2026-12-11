package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A zone line back into the instance stamped before the exit (concatenated
// logs, a clock set back) is not a return within the gap, for every kind of
// open-world exit: the pull after it starts its own run.
func TestReturnStampedBeforeExitStartsRun(t *testing.T) {
	for _, z := range outdoorZones {
		for _, tc := range []struct {
			name string
			back int64 // the return, relative to the exit
			runs int
		}{
			{"a-day-before", -day, 2},
			{"a-second-before", -1000, 2},
			// Controls.
			{"same-ms", 0, 1},
			{"within-gap", 30000, 1},
		} {
			t.Run(z.name+"/"+tc.name, func(t *testing.T) {
				first := instanceBoss(7, 2*day, 43, 20)
				out := first[len(first)-1].TimeMs + 100
				back := out + tc.back
				second := instanceBoss(8, back+1, 43, 20)
				es := append([]model.Event{raidZone(2*day - 5)}, first...)
				es = append(es, outdoorZone(out, z.id, z.difficulty), raidZone(back))
				es = append(es, second...)
				r := build(t, es, params())
				if len(r.Runs) != tc.runs {
					t.Fatalf("runs=%d want %d", len(r.Runs), tc.runs)
				}
				if tc.runs == 2 && (len(r.Runs[0].Fights) != 1 || r.Runs[0].EndMs != out || len(r.Runs[1].Fights) != 1 || r.Runs[1].StartMs != back+1) {
					t.Fatalf("first: fights=%d end=%d want %d; second: fights=%d start=%d", len(r.Runs[0].Fights), r.Runs[0].EndMs, out, len(r.Runs[1].Fights), r.Runs[1].StartMs)
				}
			})
		}
	}
}
