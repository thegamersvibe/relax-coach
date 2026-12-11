package fights

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// loggerPlayer is a player the log's writer is (COMBATLOG_OBJECT_AFFILIATION_MINE).
func loggerPlayer(name string) model.Actor {
	a := modeltest.Player(name)
	a.Flags = 0x511
	return a
}

// session is one complete logging session in the raid: its header, the zone
// line, a boss pull its logger damages, a player death just after the END,
// and (optionally) a zone exit 5 minutes later. Times start at start.
func session(start, id int64, logger model.Actor, exit bool) []model.Event {
	boss := instanceBoss(id, start+1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	es := []model.Event{headerAt(start, headerRaw), raidZone(start + 1)}
	es = append(es, boss[:len(boss)-1]...)
	es = append(es, modeltest.At(end-1000).Src(logger).Dst(giant).Damage(100, -1).Build(), boss[len(boss)-1], scopeDeath(end+550))
	if exit {
		es = append(es, outdoorZone(end+300000, 0, 0))
	}
	return es
}

func sessionDeath(es []model.Event) int64 {
	for _, e := range es {
		if e.IsDeath() {
			return e.TimeMs
		}
	}
	return -1
}

type runSummary struct {
	night  string
	fights []string
	start  int64
	death  bool // the run's span holds its session's death
}

// summarize reads the runs of sessions whose deaths are at deathAt, in order.
func summarize(r Result, deathAt ...int64) []runSummary {
	var out []runSummary
	for i, run := range r.Runs {
		s := runSummary{night: run.NightID, start: run.StartMs}
		if i < len(deathAt) {
			s.death = run.StartMs <= deathAt[i] && deathAt[i] <= run.EndMs
		}
		for _, f := range run.Fights {
			s.fights = append(s.fights, f.ID)
		}
		out = append(out, s)
	}
	return out
}

// A second, complete session (another character logging, a different
// logger) appended to the file after the first, stamped earlier or later,
// never changes the first session's run: the same runs, fights and deaths
// as each session read alone. Review repro (r5): a session stamped a day
// earlier ended the first run at its header and counted the first run's
// death outside.
//
// One shape is a /reload by the rules: the first session ends inside the
// instance (no exit) and the second's header comes within ReentryGapMs
// after its last line, then a zone line back into the same instance (a
// relog to another character in the raid writes exactly that). Both
// sessions' boss lines name the same raid members, so it joins the first
// run, as TestHeaderInsideInstanceRejoins pins; nothing is lost (one run
// with both bosses and both deaths). Sessions with no player in common stay
// apart (TestReloadWithOtherRosterSplits).
func TestAppendedSessionKeepsEarlierRun(t *testing.T) {
	first, second := loggerPlayer("Dara-Stone-PvP-EU"), loggerPlayer("Evan-Oak-PvP-EU")
	for _, exitA := range []bool{false, true} {
		for _, shift := range []time.Duration{-24 * time.Hour, -time.Hour, -30 * time.Second, time.Second, 30 * time.Second, 62 * time.Second, 5 * time.Minute, 29 * time.Minute, 24 * time.Hour} {
			t.Run(fmt.Sprintf("exit-%t/shift-%s", exitA, shift), func(t *testing.T) {
				a := session(0, 7, first, exitA)
				b := session(shift.Milliseconds(), 8, second, true)
				aDeath, bDeath := sessionDeath(a), sessionDeath(b)
				if reload := shift.Milliseconds() - a[len(a)-1].TimeMs; !exitA && reload >= 0 && reload < params().ReentryGapMs {
					for _, mode := range deathModes {
						r := deathResult(t, append(slices.Clone(a), b...), mode)
						if len(r.Runs) != 1 || len(r.Runs[0].Fights) < 2 || r.PlayerDeathsOutsideRuns != 0 || r.Runs[0].EndMs < bDeath {
							t.Fatalf("%s: runs=%d deaths outside=%d want the /reload reading: one run with both bosses and deaths", mode, len(r.Runs), r.PlayerDeathsOutsideRuns)
						}
					}
					return
				}
				for _, mode := range deathModes {
					alone := append(summarize(deathResult(t, a, mode), aDeath), summarize(deathResult(t, b, mode), bDeath)...)
					deaths := deathResult(t, a, mode).PlayerDeathsOutsideRuns + deathResult(t, b, mode).PlayerDeathsOutsideRuns
					r := deathResult(t, append(slices.Clone(a), b...), mode)
					got := summarize(r, aDeath, bDeath)
					if len(alone) != 2 || !alone[0].death || !alone[1].death || !slices.EqualFunc(got, alone, func(x, y runSummary) bool {
						return x.night == y.night && x.start == y.start && x.death == y.death && slices.Equal(x.fights, y.fights)
					}) || r.PlayerDeathsOutsideRuns != deaths {
						t.Fatalf("%s: runs %v deaths outside=%d, want each session as read alone %v, %d", mode, got, r.PlayerDeathsOutsideRuns, alone, deaths)
					}
				}
			})
		}
	}
}

// A /reload is the same logger's session: a header inside the instance, the
// same zone again within ReentryGapMs, then the logger's own lines. The run
// goes on (one run, both bosses), as TestHeaderInsideInstanceRejoins pins
// for a log that never names its logger.
func TestReloadSameLoggerRejoins(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	for _, shift := range []time.Duration{62 * time.Second, 5 * time.Minute, 29 * time.Minute} {
		t.Run(shift.String(), func(t *testing.T) {
			es := append(session(0, 7, logger, false), session(shift.Milliseconds(), 8, logger, true)...)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) != 1 || len(r.Runs[0].Fights) < 2 || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d deaths outside=%d want one run with both bosses", mode, len(r.Runs), r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}

// Known limit (#161, also on main): lines after a quiet stretch (no line
// for longer than PullGapMs) are not corroborated, and an ending line
// stamped before them reads as the clock coming back, as after a spiked
// burst (TestEndingBeforeCorroboratedEndDropsSpikedBurst). The run ends at
// its last corroborated line and the death after the stretch is counted
// outside every run, never dropped silently: trash at 1 s and 2 s, quiet,
// trash at 62 s and 63 s with a death at 63.5 s, then a header stamped a
// day, an hour or a minute before 2 s, or 1 ms before it.
func TestQuietStretchAfterEarlierEndingIsOutsideTheRun(t *testing.T) {
	hit := func(ms int64) model.Event { return modeltest.At(ms).Src(alia).Dst(giant).Damage(100, -1).Build() }
	for _, at := range []int64{2000 - 86400000, 2000 - 3600000, 2000 - 60000, 1999} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw), raidZone(1), hit(1000), hit(2000), hit(62000), hit(63000), scopeDeath(63500), headerAt(at, headerRaw)}
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) == 0 || r.Runs[0].EndMs != 2000 || r.PlayerDeathsOutsideRuns != 1 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want the raid run first ending 2000, the death counted outside", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}
