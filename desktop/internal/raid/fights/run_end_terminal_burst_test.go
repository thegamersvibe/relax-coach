package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A burst of clock-spiked lines as the run's last fight lines (a damage
// line and a player death stamped an hour late, after the boss's END), then
// the line that ends the run with a normal clock, more than PullGapMs
// before the burst: the clock came back, so the burst does not count and
// the run ends at that line (a zone exit, an open-world map exit, a header
// or another instance), as on c47f3ec. The spiked death stays outside the
// run. Review repro (r4): the legacy exit ran the run to the spiked death.
func TestTerminalClockSpikedBurstThenEndingKeepsRunEnd(t *testing.T) {
	const hour = int64(3600000)
	boss := instanceBoss(7, 1000, 43, 20)
	last := boss[len(boss)-1].TimeMs
	end := last + 339000
	for _, n := range []int{1, 2, 3} {
		for _, tc := range []struct {
			name string
			tail model.Event
		}{
			{"legacy-exit", outdoorZone(end, 0, 0)},
			{"open-world-exit", outdoorZone(end, 1, 0)},
			{"header", headerAt(end, headerRaw)},
			{"other-instance", outdoorZone(end, 42, 2)},
		} {
			t.Run(fmt.Sprintf("burst-%d/%s", n, tc.name), func(t *testing.T) {
				es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, boss...)
				for i := range n - 1 {
					es = append(es, modeltest.At(last+500+hour+int64(i)*1000).Src(giant).Dst(alia).Damage(100, -1).Build())
				}
				es = append(es, scopeDeath(last+550+hour+int64(n-1)*1000), tc.tail)
				for _, mode := range deathModes {
					r := deathResult(t, es, mode)
					if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
						t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
					}
					if run := r.Runs[0]; run.EndMs != end || r.PlayerDeathsOutsideRuns != 1 {
						t.Fatalf("%s: end=%d deaths outside=%d want %d, 1 (the burst starts at %d)", mode, run.EndMs, r.PlayerDeathsOutsideRuns, end, last+500+hour)
					}
				}
			})
		}
	}
}
