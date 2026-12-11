package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A run that ends without a zone exit never ends before a line it read: a
// trailing line stamped before the run's last line (a same-instance zone
// line, or a header that starts a new session) leaves the tail death on
// that last line in the run. A zone exit stays the run's end
// (TestPlayerDeathsOutsideRuns/clock-spike-past-final-end). Review repro: a
// boss, a death 550 ms after its end, then a same-instance zone line
// stamped 1 ms before the death, and the log ends.
func TestRunEndNeverBeforeItsLastLine(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	death := last + 550
	for _, tc := range []struct {
		name  string
		after model.Event
	}{
		{"same-instance-zone-line", raidZone(death - 1)},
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
