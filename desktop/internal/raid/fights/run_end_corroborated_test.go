package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A boss's END corroborates the run's clock: its line follows its START by
// the fight length the server wrote. The boss's last swing and a player's
// death come 1.5 s before the END, then the line that ends the run is stamped
// more than PullGapMs before the END (a mis-stamped exit, a header, another
// instance, or a later session's header written a day earlier). That line
// never rolls the corroborated clock back: the run ends at the END and the
// death stays in it. Review repro (r5): the ending line's reset ended the run
// at that line and counted the death outside. Exactly PullGapMs back kept it.
func TestEarlyStampedEndingKeepsCorroboratedClock(t *testing.T) {
	const gap, day = int64(10000), int64(86400000) // params().PullGapMs
	boss := instanceBoss(7, 1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	for _, back := range []int64{gap, gap + 1, 3 * gap, day} {
		at := end - back
		for _, tc := range []struct {
			name string
			tail model.Event
		}{
			{"legacy-exit", outdoorZone(at, 0, 0)},
			{"open-world-exit", outdoorZone(at, 1, 0)},
			{"header", headerAt(at, headerRaw)},
			{"other-instance", outdoorZone(at, 42, 2)},
		} {
			t.Run(fmt.Sprintf("back-%d/%s", back, tc.name), func(t *testing.T) {
				es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, boss[:len(boss)-1]...)
				es = append(es, modeltest.At(end-1500).Src(giant).Dst(alia).Damage(100, -1).Build(), scopeDeath(end-1450), boss[len(boss)-1], tc.tail)
				for _, mode := range deathModes {
					r := deathResult(t, es, mode)
					if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
						t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
					}
					if run := r.Runs[0]; run.EndMs != end || r.PlayerDeathsOutsideRuns != 0 {
						t.Fatalf("%s: end=%d deaths outside=%d want %d, 0 (the ending line is at %d)", mode, run.EndMs, r.PlayerDeathsOutsideRuns, end, at)
					}
				}
			})
		}
	}
}

// The same holds for a death the run's lines corroborate after the END (a
// tail death within PullGapMs of it), and for trash with no END at all: a
// fight line within PullGapMs of the run's corroborated clock is itself
// corroborated, so a later session's header stamped before it (a day or a
// minute earlier) never ends the run before it.
func TestEarlyStampedEndingKeepsAcceptedFightLines(t *testing.T) {
	const day = int64(86400000)
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	boss := instanceBoss(7, 1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	for _, shape := range []struct {
		name string
		es   []model.Event
		last int64
	}{
		{"tail-death", append(append([]model.Event{}, boss...), scopeDeath(end+550)), end + 550},
		{"trash", []model.Event{hit(20000), hit(25000), hit(30000), scopeDeath(30500)}, 30500},
	} {
		for _, back := range []int64{60000, day} {
			t.Run(fmt.Sprintf("%s/back-%d", shape.name, back), func(t *testing.T) {
				es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, shape.es...)
				es = append(es, headerAt(shape.last-back, headerRaw))
				for _, mode := range deathModes {
					r := deathResult(t, es, mode)
					if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
						t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
					}
					if run := r.Runs[0]; run.EndMs != shape.last || r.PlayerDeathsOutsideRuns != 0 {
						t.Fatalf("%s: end=%d deaths outside=%d want %d, 0", mode, run.EndMs, r.PlayerDeathsOutsideRuns, shape.last)
					}
				}
			})
		}
	}
}
