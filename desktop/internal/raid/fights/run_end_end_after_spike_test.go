package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A boss's END that brings the clock back after two spiked lines still
// corroborates the run's clock: the END follows its START by the fight
// length the server wrote. The boss's last swing and a player's death come
// 1.5 s before the END, after a quiet stretch from the pull; two swings
// stamped 20 s and 21 s after the END come before it; the exit is stamped
// before the END. The run ends at the END with the death in it. Review
// finding (r6, item 3, also on main): the END reset the clock without
// recording it as corroborated, so an exit 10,001 ms before it ended the
// run there and counted the death outside.
func TestEndAfterSpikedLinesKeepsCorroboratedClock(t *testing.T) {
	boss := instanceBoss(7, 1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(giant).Dst(alia).Damage(100, -1).Build() }
	for _, back := range []int64{10001, 1, 0, -1, -339000} {
		t.Run(fmt.Sprint("exit-before-end-", back), func(t *testing.T) {
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, boss[:len(boss)-1]...)
			es = append(es, hit(end-1500), scopeDeath(end-1450), hit(end+20000), hit(end+21000), boss[len(boss)-1], outdoorZone(end-back, 0, 0))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
				}
				if run := r.Runs[0]; run.EndMs != max(end, end-back) || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: end=%d deaths outside=%d want %d, 0", mode, run.EndMs, r.PlayerDeathsOutsideRuns, max(end, end-back))
				}
			}
		})
	}
}

// The clock coming back is corroborated only when the chain reaches it: a
// death stamped half an hour late after an hour-late burst comes back from
// the burst but is still spiked, so it stays outside the run whatever the
// exit's stamp.
func TestComeBackOffTheChainNotCorroborated(t *testing.T) {
	const hour = int64(3600000)
	boss := instanceBoss(7, 1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(giant).Dst(alia).Damage(100, -1).Build() }
	for _, exit := range []int64{end - 1, end + 5000} {
		t.Run(fmt.Sprint("exit-", exit-end), func(t *testing.T) {
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, boss...)
			es = append(es, hit(end+hour), hit(end+hour+1000), scopeDeath(end+hour/2), outdoorZone(exit, 0, 0))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
				}
				if run := r.Runs[0]; run.EndMs != max(end, exit) || r.PlayerDeathsOutsideRuns != 1 {
					t.Fatalf("%s: end=%d deaths outside=%d want %d, 1", mode, run.EndMs, r.PlayerDeathsOutsideRuns, max(end, exit))
				}
			}
		})
	}
}

// Lines that bring the clock back from a burst reset the run's latest clock
// to their own, even off the chain: trash after a quiet stretch (more than
// pull_gap_ms after the boss END, so not corroborated) that follows an
// hour-late burst, with the exit stamped within pull_gap_ms before its death,
// ends the run at the death, as without the burst.
func TestComeBackOffTheChainResetsLatestClock(t *testing.T) {
	const hour = int64(3600000)
	boss := instanceBoss(7, 1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	trash := end + 15000
	for _, burst := range []int{0, 1, 2} {
		t.Run(fmt.Sprint("burst-", burst), func(t *testing.T) {
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, boss...)
			for i := range burst {
				es = append(es, hit(end+hour+int64(i)*1000))
			}
			es = append(es, hit(trash), scopeDeath(trash+500), outdoorZone(trash, 0, 0))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
				}
				if run := r.Runs[0]; run.EndMs != trash+500 || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: end=%d deaths outside=%d want %d, 0", mode, run.EndMs, r.PlayerDeathsOutsideRuns, trash+500)
				}
			}
		})
	}
}
