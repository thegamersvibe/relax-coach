package fights

import (
	"fmt"

	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A player death stamped an hour late inside a boss pull (a clock spike on
// the death line) does not move the run's end, however the run ends: the
// end stays the boss's END line (end of log) or the line that ends the run
// (a header, another instance, a zone exit), and the spiked death stays
// beyond the run's end, where death.Review excludes it
// (TestRunEndClockSpike). Review repro (r3c): before the bound the end of
// log, header and other-instance endings ran to the spike.
func TestClockSpikedDeathKeepsRunEnd(t *testing.T) {
	const hour = int64(3600000)
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	spike := int64(1000) + hour
	for _, tc := range []struct {
		name string
		tail []model.Event
		end  int64
	}{
		{"eof", nil, last},
		{"header", []model.Event{headerAt(last+1000, headerRaw)}, last + 1000},
		{"other-instance", []model.Event{outdoorZone(last+1000, 42, 2)}, last + 1000},
		{"zone-exit", []model.Event{outdoorZone(last+1000, 0, 0)}, last + 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw), raidZone(1)}
			es = append(es, first[:len(first)-1]...)
			es = append(es, scopeDeath(spike), first[len(first)-1])
			es = append(es, tc.tail...)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
				}
				run := r.Runs[0]
				if run.EndMs != tc.end || run.Fights[0].EndMs != last {
					t.Fatalf("%s: end=%d fight end=%d want %d, %d (the spike is at %d)", mode, run.EndMs, run.Fights[0].EndMs, tc.end, last, spike)
				}
				if r.PlayerDeathsOutsideRuns != 1 {
					t.Fatalf("%s: deaths outside=%d want the spiked death outside", mode, r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}

// The bound is measured from the run's own clock: the later of its previous
// line and the latest fight line or death already counted (a boss's END is
// also measured from its START plus the fight length it carries). A pull
// after a quiet gap longer than PullGapMs still counts once its lines run
// on; a line stamped far back does not stop the next death from counting.
// A death at PullGapMs after the run's clock counts, one past it does not.
// Each shape ends with a same-instance zone line stamped before the death,
// then the log ends.
func TestRunEndBoundMeasuredFromRunsClock(t *testing.T) {
	const gap = int64(10000) // params().PullGapMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	boss := instanceBoss(7, 1000, 43, 20)
	last := boss[len(boss)-1].TimeMs
	for _, tc := range []struct {
		name    string
		es      []model.Event
		death   int64
		outside int64
	}{
		{"pull-after-quiet-gap", []model.Event{hit(1000), hit(2000), hit(62000), hit(63000)}, 63500, 0},
		{"after-earlier-stamped-line", append(append([]model.Event{}, boss...), raidZone(10)), last + 550, 0},
		{"at-pull-gap", append([]model.Event{}, boss...), last + gap, 0},
		{"past-pull-gap", append([]model.Event{}, boss...), last + gap + 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{raidZone(1)}, tc.es...)
			es = append(es, scopeDeath(tc.death), raidZone(tc.death-1))
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) != 1 {
					t.Fatalf("%s: runs=%d want 1", mode, len(r.Runs))
				}
				if got := r.Runs[0].EndMs >= tc.death; got != (tc.outside == 0) || r.PlayerDeathsOutsideRuns != tc.outside {
					t.Fatalf("%s: end=%d death=%d deaths outside=%d want %d", mode, r.Runs[0].EndMs, tc.death, r.PlayerDeathsOutsideRuns, tc.outside)
				}
			}
		})
	}
}

// A line outside every fight that is no death (a combatant line, a repeated
// same-instance zone line) does not raise the run's end even within
// PullGapMs of the run's clock: a boss, that line 5 s after its END (past
// TailMs), then a same-instance zone line stamped before it, and the log
// ends at that zone line's clock. Within PullGapMs the ending line's reset
// does not apply, so this pins both lines (TestClockSpikeAsLastRunLine
// KeepsRunEnd's +2 h lines are now also caught by that reset).
func TestNonFightLineNearRunClockKeepsRunEnd(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	for _, tc := range []struct {
		name string
		line model.Event
	}{
		{"combatant-info", modeltest.At(last + 5000).Info(model.Combatant{PlayerID: bram.ID}).Build()},
		{"same-instance-zone-line", raidZone(last + 5000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{raidZone(1)}, first...)
			es = append(es, tc.line, raidZone(last+4000))
			if r := only(t, build(t, es, params())); r.EndMs != last+4000 {
				t.Fatalf("end=%d want the zone line %d (the %s is at %d)", r.EndMs, last+4000, tc.name, last+5000)
			}
		})
	}
}

// A pull that rejoins the run it names (no zone line back) clears the
// pending exit, as a zone return does: the run then ends at its own last
// line (a combatant line after the pull, then the log ends) or at the line
// that ends it (another instance), not at its latest fight line.
func TestEncounterReturnEndsAtItsOwnLines(t *testing.T) {
	_, second, _, es := encounterEntryLog(outdoorZones[0], 30000, 43)
	last := second[len(second)-1].TimeMs
	for _, tc := range []struct {
		name string
		tail model.Event
	}{
		{"eof", modeltest.At(last + 5000).Info(model.Combatant{PlayerID: bram.ID}).Build()},
		{"other-instance", outdoorZone(last+5000, 42, 2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := build(t, append(append([]model.Event{}, es...), tc.tail), params())
			if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 || len(r.Runs[0].Fights) != 2 || r.Runs[0].EndMs != last+5000 {
				t.Fatalf("runs=%d first run end=%d want one raid run with both bosses ending at %d", len(r.Runs), r.Runs[0].EndMs, last+5000)
			}
		})
	}
}

// A burst of fight lines stamped an hour late inside a boss pull (the clock
// spikes for several lines, then comes back) does not move the run's end
// either: the first spiked line misses the bound, and the next ones are
// within PullGapMs of it, but the boss's END line comes back more than
// PullGapMs before them, so the burst no longer counts. The run ends where
// it ended before the run tracked its latest clock (c47f3ec): at the boss's
// END line (end of log) or at the line that ends the run. Review repro
// (r3d): two damage lines at +1 h inside the pull ended the run at the
// spike on every ending.
func TestClockSpikedBurstKeepsRunEnd(t *testing.T) {
	const hour = int64(3600000)
	boss := instanceBoss(7, 1000, 43, 20)
	last := boss[len(boss)-1].TimeMs
	for _, n := range []int{1, 2, 3, 5} {
		for _, tc := range []struct {
			name string
			tail []model.Event
			end  int64
		}{
			{"eof", nil, last},
			{"header", []model.Event{headerAt(last+1000, headerRaw)}, last + 1000},
			{"other-instance", []model.Event{outdoorZone(last+1000, 42, 2)}, last + 1000},
			{"zone-exit", []model.Event{outdoorZone(last+1000, 0, 0)}, last + 1000},
		} {
			t.Run(fmt.Sprintf("burst-%d/%s", n, tc.name), func(t *testing.T) {
				es := []model.Event{headerAt(0, headerRaw), raidZone(1)}
				es = append(es, boss[:len(boss)-1]...)
				for i := range n {
					es = append(es, modeltest.At(1004+hour+int64(i)*1000).Src(alia).Dst(giant).Damage(100, -1).Build())
				}
				es = append(es, boss[len(boss)-1])
				es = append(es, tc.tail...)
				r := build(t, es, params())
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
					t.Fatalf("runs=%d want the raid run first", len(r.Runs))
				}
				if run := r.Runs[0]; run.EndMs != tc.end || run.Fights[0].EndMs != last {
					t.Fatalf("end=%d fight end=%d want %d, %d (the burst starts at %d)", run.EndMs, run.Fights[0].EndMs, tc.end, last, 1004+hour)
				}
			})
		}
	}
}

// A fight line stamped more than PullGapMs before the run's latest counted
// clock means the clock came back: that clock is reset to it, and a run
// ended by the end of the log ends there (never before its start, nor
// before the run's corroborated clock). One stamped exactly PullGapMs
// before it changes nothing. Trash at 20 s, then a burst stamped an hour
// late at 20 s and 25 s (the first misses the bound, the second counts but
// is not corroborated), then a line PullGapMs (or one more ms) before the
// burst's 25 s, and the log ends. Without the burst, trash at 20 s and 25 s
// is corroborated: a line back past PullGapMs never ends the run before it.
func TestRunClockComesBackPastPullGap(t *testing.T) {
	const gap, hour = int64(10000), int64(3600000) // params().PullGapMs
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	for _, tc := range []struct {
		name  string
		shift int64 // the clock of the 20 s and 25 s lines after the first
		back  int64
		end   int64
	}{
		{"at-pull-gap", hour, hour + 25000 - gap, hour + 25000},
		{"past-pull-gap", hour, hour + 25000 - gap - 1, hour + 25000 - gap - 1},
		{"corroborated/at-pull-gap", 0, 25000 - gap, 25000},
		{"corroborated/past-pull-gap", 0, 25000 - gap - 1, 25000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := []model.Event{raidZone(1), hit(20000)}
			if tc.shift != 0 {
				es = append(es, hit(tc.shift+20000))
			}
			es = append(es, hit(tc.shift+25000), hit(tc.back))
			r := only(t, build(t, es, params()))
			if r.EndMs != tc.end {
				t.Fatalf("end=%d want %d (the line back is at %d)", r.EndMs, tc.end, tc.back)
			}
		})
	}
}

// A line outside every fight with a clock spike (a combatant line or a
// same-instance zone line stamped +2 h) as the run's last line, with no
// fight line after it to bring the clock back, does not move the end of a
// run ended by a header or another instance: a boss, the spiked line, then
// the ending line 7 s after the boss's END.
func TestClockSpikeAsLastRunLineKeepsRunEnd(t *testing.T) {
	const hour = int64(3600000)
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	for _, spike := range []struct {
		name string
		e    model.Event
	}{
		{"combatant-info", modeltest.At(last + 2*hour).Info(model.Combatant{PlayerID: bram.ID}).Build()},
		{"same-instance-zone-line", raidZone(last + 2*hour)},
	} {
		for _, tail := range []struct {
			name string
			e    model.Event
		}{
			{"header", headerAt(last+7000, headerRaw)},
			{"other-instance", outdoorZone(last+7000, 42, 2)},
		} {
			t.Run(spike.name+"/"+tail.name, func(t *testing.T) {
				es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
				es = append(es, spike.e, tail.e)
				r := build(t, es, params())
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 || r.Runs[0].EndMs != last+7000 {
					t.Fatalf("runs=%d end=%d want the raid run first ending %d (the spike is at %d)", len(r.Runs), r.Runs[0].EndMs, last+7000, last+2*hour)
				}
			})
		}
	}
}

// A new session stamped just before the previous run's end (within
// PullGapMs, so no line of it resets the clock) ends at its own last line,
// not at the previous run's latest clock: a boss, a new header 5 s before
// its END, a zone line and trash, and the log ends.
func TestRunEndIsOwnRunsClockJustBeforePreviousEnd(t *testing.T) {
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	es := append([]model.Event{raidZone(1)}, first...)
	es = append(es, headerAt(last-5000, headerRaw), raidZone(last-4500), hit(last-4000), hit(last-3000))
	r := build(t, es, params())
	if len(r.Runs) != 2 || r.Runs[0].EndMs != last || r.Runs[1].EndMs != last-3000 {
		t.Fatalf("runs=%d ends=%v want 2 runs ending %d and %d", len(r.Runs), runEnds(r), last, last-3000)
	}
}

func runEnds(r Result) []int64 {
	var ends []int64
	for _, x := range r.Runs {
		ends = append(ends, x.EndMs)
	}
	return ends
}
