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

// The line that ends a run (another instance's zone line, a zone exit)
// stamped more than PullGapMs before the run's latest counted clock means
// the clock came back: the run ends at it (never before its start, nor
// before the run's corroborated clock). One stamped exactly PullGapMs
// before it keeps the run's latest clock. Trash at 20 s, a burst stamped
// an hour late at 20 s and 25 s, then the ending line PullGapMs (or one
// more ms) before the burst's 25 s. Without the burst, trash at 20 s and
// 25 s is corroborated: the ending line never ends the run before it.
func TestRunEndingComesBackPastPullGap(t *testing.T) {
	const gap, hour = int64(10000), int64(3600000) // params().PullGapMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	for _, ending := range []struct {
		name string
		at   func(int64) model.Event
	}{
		{"other-instance", func(ms int64) model.Event { return outdoorZone(ms, 42, 2) }},
		{"zone-exit", func(ms int64) model.Event { return outdoorZone(ms, 0, 0) }},
	} {
		for _, tc := range []struct {
			name  string
			shift int64
			back  int64
			end   int64
		}{
			{"at-pull-gap", hour, hour + 25000 - gap, hour + 25000},
			{"past-pull-gap", hour, hour + 25000 - gap - 1, hour + 25000 - gap - 1},
			{"corroborated/at-pull-gap", 0, 25000 - gap, 25000},
			{"corroborated/past-pull-gap", 0, 25000 - gap - 1, 25000},
		} {
			t.Run(ending.name+"/"+tc.name, func(t *testing.T) {
				es := []model.Event{raidZone(1), hit(20000)}
				if tc.shift != 0 {
					es = append(es, hit(tc.shift+20000))
				}
				es = append(es, hit(tc.shift+25000), ending.at(tc.back))
				r := build(t, es, params())
				if len(r.Runs) == 0 || r.Runs[0].EndMs != tc.end {
					t.Fatalf("runs=%d ends=%v want the raid run first ending %d (the ending line is at %d)", len(r.Runs), runEnds(r), tc.end, tc.back)
				}
			})
		}
	}
}

// A burst of fight lines stamped an hour late inside a boss pull, then the
// boss's END, a player death 550 ms after it, and a zone exit stamped 5 s
// before that death (buffered lines). The END brings the clock back, so the
// death counts and the run ends at it, not at the earlier-stamped exit. The
// ending line's reset alone would end the run at the exit and drop the
// death: the fight line's reset is what keeps it.
func TestClockSpikedBurstThenEarlierStampedExitKeepsTailDeath(t *testing.T) {
	const hour = int64(3600000)
	boss := instanceBoss(7, 1000, 43, 20)
	last := boss[len(boss)-1].TimeMs
	for _, n := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("burst-%d", n), func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw), raidZone(1)}
			es = append(es, boss[:len(boss)-1]...)
			for i := range n {
				es = append(es, modeltest.At(1004+hour+int64(i)*1000).Src(alia).Dst(giant).Damage(100, -1).Build())
			}
			es = append(es, boss[len(boss)-1], scopeDeath(last+550), outdoorZone(last+550-5000, 0, 0))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
				}
				if run := r.Runs[0]; run.EndMs != last+550 || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: end=%d deaths outside=%d want %d, 0", mode, run.EndMs, r.PlayerDeathsOutsideRuns, last+550)
				}
			}
		})
	}
}
