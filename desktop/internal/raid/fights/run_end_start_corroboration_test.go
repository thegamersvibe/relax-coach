package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// spikedEndEvents is a boss pull whose END is stamped 20 s late (81,000 ms)
// and reports fightMs: the run's clock starts with a combatant line at
// 100 ms, the START is stamped at startMs with its combatant line at
// 1,001 ms, the pull's hits come at 49,999 to 51,000 ms, the boss's swing
// and a player's death at 59,500 / 59,550 ms, a copy of them spiked to
// 80,500 / 80,550 ms, two more spiked swings at 101,500 / 102,500 ms, then
// the END and a zone exit stamped 62,000 ms.
func spikedEndEvents(startMs, fightMs int64) []model.Event {
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: giant.Name, InstanceID: model.Some(43), Difficulty: 2, GroupSize: 20, Success: model.Some(1), FightMs: model.Some(fightMs)}, startMs, 81000)
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	swing := func(ms int64) model.Event { return modeltest.At(ms).Src(giant).Dst(alia).Damage(10, -1).Build() }
	info := func(ms int64) model.Event { return modeltest.At(ms).Info(model.Combatant{PlayerID: alia.ID}).Build() }
	return []model.Event{headerAt(0, headerRaw), raidZone(1), info(100), start, info(1001), hit(49999), hit(50000), swing(51000),
		swing(59500), scopeDeath(59550), swing(80500), scopeDeath(80550), swing(101500), swing(102500), end, outdoorZone(62000, 0, 0)}
}

// A boss's END corroborates the run's clock only through a START that is
// itself on the chain, and only when the START plus the fight length the
// END reports agrees with the END's own stamp within PullGapMs. Review
// repro (#154 r6, item 1): with the START stamped 46,000 ms instead of
// 1,000 ms, START + 60,000 ms let the END spiked to 81,000 ms count as
// corroborated, the run ended there and both copies of the death were the
// run's (main before #154 ended it at the exit with one). The START at
// 21,000 ms agrees with the END but is off the chain (20.9 s after the
// run's last line); the START at 1,000 ms is on it but the END comes 20 s
// after START + 60,000 ms. Each ends the run at the exit, one death in it.
func TestSpikedStartDoesNotCorroborateEnd(t *testing.T) {
	for _, startMs := range []int64{1000, 21000, 46000} {
		t.Run(fmt.Sprint("start-", startMs), func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, spikedEndEvents(startMs, 60000), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != 62000 || r.PlayerDeathsOutsideRuns != 1 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want one run ending at the exit 62000 with one death outside", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}

// The agreement bound is inclusive: an on-chain START whose fight length
// puts the END exactly PullGapMs after its stamp (1,000 + 90,000 ms vs
// 81,000 ms) still corroborates it, so the run ends at the END with both
// deaths; 1 ms more and the END corroborates nothing.
func TestStartEndAgreementBoundary(t *testing.T) {
	for _, tc := range []struct {
		fightMs, end, outside int64
	}{
		{90000, 81000, 0},
		{90001, 62000, 1},
	} {
		t.Run(fmt.Sprint("fight-", tc.fightMs), func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, spikedEndEvents(1000, tc.fightMs), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != tc.end || r.PlayerDeathsOutsideRuns != tc.outside {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want end %d, %d outside", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, tc.end, tc.outside)
				}
			}
		})
	}
}
