package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The run's end never moves back before a line the run read: a trailing
// line stamped before the run's last line (a same-instance zone line, a zone
// exit or a header) leaves the tail death on that last line in the run.
// Review repro: a boss, a death 550 ms after its end, then a same-instance
// zone line stamped 1 ms before the death, and the log ends.
func TestRunEndNeverBeforeItsLastLine(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	death := last + 550
	for _, tc := range []struct {
		name  string
		after model.Event
	}{
		{"same-instance-zone-line", raidZone(death - 1)},
		{"zone-exit", outdoorZone(death-1, 0, 0)},
		{"open-world-map-exit", outdoorZone(death-1, 1, 0)},
		{"header", headerAt(death-1, headerRaw)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{raidZone(1)}, first...)
			es = append(es, scopeDeath(death), tc.after)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) != 1 {
					t.Fatalf("%s: runs=%d want 1", mode, len(r.Runs))
				}
				if r.Runs[0].EndMs < death || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: end=%d want >= %d, deaths outside=%d", mode, r.Runs[0].EndMs, death, r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}
