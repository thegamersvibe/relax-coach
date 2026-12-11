package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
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

// The rejoining zone line is a line the run read: a later same-instance
// zone line stamped before it does not move the end back before it.
func TestRunEndNeverBeforeItsReturnLine(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	back := out + 30000
	es := append([]model.Event{raidZone(1)}, first...)
	es = append(es, outdoorZone(out, 0, 0), raidZone(back), raidZone(back-50))
	r := only(t, build(t, es, params()))
	if r.EndMs != back {
		t.Fatalf("end=%d want the return line %d", r.EndMs, back)
	}
}

// Each run's end comes from its own lines: a later session whose clock is
// before the previous run's ends at its own last line.
func TestRunEndIsOwnRunsClock(t *testing.T) {
	first := instanceBoss(7, 5001000, 43, 20)
	second := instanceBoss(8, 3000, 43, 20)
	es := append([]model.Event{raidZone(5000000)}, first...)
	es = append(es, headerAt(1000, headerRaw), raidZone(2000))
	es = append(es, second...)
	r := build(t, es, params())
	if len(r.Runs) != 2 || r.Runs[1].EndMs != second[len(second)-1].TimeMs {
		t.Fatalf("runs=%d second end=%d want %d", len(r.Runs), r.Runs[len(r.Runs)-1].EndMs, second[len(second)-1].TimeMs)
	}
}

// A header that pauses the run (a /reload inside the instance) and then
// splits it (end of log, an outdoor zone, another instance) ends the run at
// the header, but never before a line the run read. Review repro (R3-2): a
// boss, a death 550 ms after its end, a same-instance zone line stamped
// before the death (the header is measured from it), then the pausing
// header, also stamped before the death.
func TestHeaderPauseEndsAfterItsDeath(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	death := last + 550
	for _, tc := range []struct {
		name string
		tail []model.Event
	}{
		{"eof", nil},
		{"outdoor", []model.Event{outdoorZone(death+1000, 0, 0)}},
		{"other-instance", []model.Event{modeltest.At(death+1000).Zone(42, "Invented Den", 2).Build()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
			es = append(es, scopeDeath(death), raidZone(last+100), headerAt(last+200, headerRaw))
			es = append(es, tc.tail...)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
				}
				if r.Runs[0].EndMs < death || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: end=%d want >= %d, deaths outside=%d", mode, r.Runs[0].EndMs, death, r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}
