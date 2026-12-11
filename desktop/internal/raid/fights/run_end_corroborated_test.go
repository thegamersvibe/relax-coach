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

// The chain that corroborates the clock runs in steps of at most PullGapMs,
// over any line of the run (fight or not): trash at 20 s, then a line
// exactly PullGapMs later is corroborated (one more ms is a spike, outside
// the bound), as is trash reached through quiet non-fight lines every 8 s.
// A later session's header stamped a day earlier never ends the run before
// the corroborated line.
func TestEarlyStampedEndingChainBound(t *testing.T) {
	const gap, day = int64(10000), int64(86400000) // params().PullGapMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	quiet := func(ms int64) model.Event { return modeltest.At(ms).Build() }
	for _, tc := range []struct {
		name string
		es   []model.Event
		end  int64
	}{
		{"at-pull-gap", []model.Event{hit(20000), hit(20000 + gap)}, 20000 + gap},
		{"past-pull-gap", []model.Event{hit(20000), hit(20000 + gap + 1)}, 20000},
		{"through-quiet-lines", []model.Event{hit(20000), quiet(28000), quiet(36000), hit(44000)}, 44000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			last := tc.es[len(tc.es)-1].TimeMs
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, tc.es...)
			r := build(t, append(es, headerAt(last-day, headerRaw)), params())
			if len(r.Runs) == 0 || r.Runs[0].EndMs != tc.end {
				t.Fatalf("runs=%d ends=%v want the raid run first ending %d", len(r.Runs), runEnds(r), tc.end)
			}
		})
	}
}

// A return into the instance (a zone line, or a boss pull naming it after
// an exit to another map) restarts the chain: the run's lines after it are
// corroborated, and an ending line stamped a day earlier keeps them and the
// death among them. Trash at 20 s, an exit at 30 s, the return 20 minutes
// later, then a fight with a death and no END.
func TestEarlyStampedEndingAfterReturnKeepsClock(t *testing.T) {
	const day = int64(86400000)
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	back := int64(30000 + 1200000)
	for _, ret := range []string{"zone", "encounter"} {
		t.Run(ret, func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw), raidZone(1), hit(20000), outdoorZone(30000, 0, 0)}
			if ret == "zone" {
				es = append(es, raidZone(back), hit(back+1000), hit(back+5000))
			} else {
				pull := instanceBoss(8, back, 43, 20)
				es = append(es, pull[:len(pull)-1]...)
			}
			last := es[len(es)-1].TimeMs + 500
			es = append(es, scopeDeath(last), headerAt(last-day, headerRaw))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].EndMs != last || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want the raid run first ending %d with the death", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, last)
				}
			}
		})
	}
}
