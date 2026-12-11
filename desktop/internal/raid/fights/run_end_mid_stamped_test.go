package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// An ending line stamped inside the run (after its start, more than
// PullGapMs before its latest line) still never rolls back a corroborated
// clock. Each case builds the clock one way, and a header stamped at 30 s
// into the run ends it. The run ends at its last corroborated line and the
// death before that stays in the run. The run starts 100 s into the log, so
// a chain started at 0 instead of the run's first line does not reach it.
func TestMidStampedEndingKeepsCorroboratedClock(t *testing.T) {
	const b = int64(100000) // the run's first line
	hit := func(ms int64) model.Event { return modeltest.At(b+ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	quiet := func(ms int64) model.Event { return modeltest.At(b + ms).Build() }
	death := func(ms int64) model.Event { return scopeDeath(b + ms) }
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: giant.Name, InstanceID: model.Some(43), Difficulty: 2, GroupSize: 20, Success: model.Some(1), FightMs: model.Some(60000)}, b+1000, b+61000)
	for _, tc := range []struct {
		name string
		es   []model.Event
		end  int64
	}{
		// Trash every 8 s up to 81 s; the death at 81.5 s.
		{"fight-lines", []model.Event{hit(1000), hit(9000), hit(17000), hit(25000), hit(33000), hit(41000), hit(49000), hit(57000), hit(65000), hit(73000), hit(81000), death(81500)}, 81500},
		// Trash exactly PullGapMs apart.
		{"pull-gap-steps", []model.Event{hit(1000), hit(11000), hit(21000), hit(31000), hit(41000), death(41500)}, 41500},
		// Trash at 20 s, quiet lines every 8 s, trash at 44 s.
		{"quiet-lines", []model.Event{hit(20000), quiet(28000), quiet(36000), hit(44000), death(44500)}, 44500},
		// A boss whose END, 60 s after its START, is the only line within
		// PullGapMs of the chain: a quiet line at 55 s, the death at 59.5 s.
		{"encounter-end", []model.Event{start, hit(2000), quiet(55000), death(59500), end}, 61000},
		// The chain reaches 61 s, then a fight line comes back to 40 s
		// (the run's latest clock goes back with it, the corroborated one
		// does not).
		{"clock-came-back", []model.Event{hit(1000), hit(9000), hit(17000), hit(25000), hit(33000), hit(41000), hit(49000), hit(57000), death(60500), hit(61000), hit(40000)}, 61000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{headerAt(b-1, headerRaw), raidZone(b)}, tc.es...)
			es = append(es, headerAt(b+30000, headerRaw))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].EndMs != b+tc.end || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want the raid run first ending %d with the death", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, b+tc.end)
				}
			}
		})
	}
}

// A return into the instance restarts the chain, so a header stamped
// between the exit and the return (after the run's corroborated lines
// before the exit) keeps the lines after the return and their death.
func TestMidStampedEndingAfterReturnKeepsClock(t *testing.T) {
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
			es = append(es, scopeDeath(last), headerAt(40000, headerRaw))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].EndMs != last || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want the raid run first ending %d with the death", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, last)
				}
			}
		})
	}
}

// An exit stamped before the run's latest lines ends the run at its latest
// clock, also when those lines are not corroborated: trash at 1 s and 2 s,
// a quiet stretch, trash at 62 s and 63 s and a death at 63.5 s, then the
// exit (a zone exit, or a header's pause followed by the end of the log)
// stamped 60 s in.
func TestExitStampedBeforeUncorroboratedLinesKeepsThem(t *testing.T) {
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	for _, tc := range []struct {
		name string
		tail []model.Event
	}{
		{"zone-exit", []model.Event{outdoorZone(60000, 0, 0)}},
		{"header-pause", []model.Event{raidZone(60000), headerAt(60100, headerRaw)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw), raidZone(1), hit(1000), hit(2000), hit(62000), hit(63000), scopeDeath(63500)}
			es = append(es, tc.tail...)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].EndMs != 63500 || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want the raid run first ending 63500 with the death", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}
