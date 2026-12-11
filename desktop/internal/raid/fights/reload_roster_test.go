package fights

import (
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// recast swaps the players of es by id: their source, target and combatant
// info lines.
func recast(es []model.Event, to map[string]model.Actor) []model.Event {
	out := slices.Clone(es)
	for i := range out {
		if a, ok := to[out[i].Src.ID]; ok {
			out[i].Src = a
		}
		if a, ok := to[out[i].Dst.ID]; ok {
			out[i].Dst = a
		}
		if out[i].Info != nil {
			if a, ok := to[out[i].Info.PlayerID]; ok {
				info := *out[i].Info
				info.PlayerID = a.ID
				out[i].Info = &info
			}
		}
	}
	return out
}

// A header inside the instance and a zone line back into it within
// ReentryGapMs join the run only when the lines after it share a player with
// it. Review repro (r6 item 2): two independent sessions (no player in
// common, the first without an exit) were published as one night. Each is
// now read as alone: the same runs, fights and deaths.
func TestReloadWithOtherRosterSplits(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := map[string]model.Actor{
		logger.ID: loggerPlayer("Evan-Oak-PvP-EU"),
		alia.ID:   groupPlayer("Cara-Reed-PvP-EU"),
		bram.ID:   groupPlayer("Dane-Fern-PvP-EU"),
	}
	for _, shift := range []time.Duration{62 * time.Second, 5 * time.Minute, 29 * time.Minute} {
		for _, kind := range []string{"pull", "header-after-stranger"} {
			t.Run(shift.String()+"/"+kind, func(t *testing.T) {
				a := session(0, 7, logger, false)
				b := recast(session(shift.Milliseconds(), 8, logger, true), other)
				if kind == "header-after-stranger" {
					// another /reload 500 ms after the other session's first
					// fight line, still within pull_gap_ms of it
					at := b[1].TimeMs + 1
					b = slices.Insert(b, 2, modeltest.At(at).Src(other[alia.ID]).Dst(giant).Damage(100, -1).Build(), headerAt(at+500, headerRaw), raidZone(at+501))
				}
				aDeath, bDeath := sessionDeath(a), sessionDeath(b)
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

// The log ends while the zone line back is held after another session's
// first fight line: the run still ends at the header, not at that line.
func TestReloadWithOtherRosterAtEndOfLogSplits(t *testing.T) {
	a := session(0, 7, loggerPlayer("Dara-Stone-PvP-EU"), false)
	at := a[len(a)-1].TimeMs + 60000
	es := append(slices.Clone(a), headerAt(at, headerRaw), raidZone(at+1), modeltest.At(at+2).Src(groupPlayer("Cara-Reed-PvP-EU")).Dst(giant).Damage(100, -1).Build())
	for _, mode := range deathModes {
		r := deathResult(t, es, mode)
		if len(r.Runs) == 0 || r.Runs[0].EndMs != at {
			t.Fatalf("%s: runs=%d ends=%v want the first run ending at the header %d", mode, len(r.Runs), runEnds(r), at)
		}
	}
}

// Controls for the roster check. A /reload by the same raid joins (one run,
// both bosses, both deaths): the same players; and a relog to an alt whose
// own fight line comes first, another raid member's line within pull_gap_ms
// after it.
func TestReloadWithSharedRosterJoins(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	alt := groupPlayer("Fenn-Stone-PvP-EU")
	for _, shift := range []time.Duration{62 * time.Second, 5 * time.Minute, 29 * time.Minute} {
		for _, kind := range []string{"same-roster", "alt-first"} {
			t.Run(shift.String()+"/"+kind, func(t *testing.T) {
				a := session(0, 7, logger, false)
				b := session(shift.Milliseconds(), 8, logger, true)
				switch kind {
				case "alt-first":
					b = recast(b, map[string]model.Actor{logger.ID: alt, bram.ID: alt})
					// the alt's own swing first; alia's lines come 1 s later
					at := b[1].TimeMs + 1
					b = slices.Insert(b, 2, modeltest.At(at).Src(alt).Dst(giant).Damage(100, -1).Build())
				}
				for _, mode := range deathModes {
					r := deathResult(t, append(slices.Clone(a), b...), mode)
					if len(r.Runs) != 1 || len(r.Runs[0].Fights) < 2 || r.PlayerDeathsOutsideRuns != 0 {
						t.Fatalf("%s: runs=%d deaths outside=%d want one run with both bosses and deaths", mode, len(r.Runs), r.PlayerDeathsOutsideRuns)
					}
				}
			})
		}
	}
}

// A reload whose lines name no player before the next (idle, same-format)
// header keeps waiting across it: the same raid's later lines confirm the
// join (one run with both bosses and deaths), as on main 0a80e40. (Between
// the follow-up to #154 and the review of #166 this split; the pre-review
// showed that dropped the earlier trash and its death.)
func TestReloadIdleDoubleReloadJoinsOnRoster(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	for _, shift := range []time.Duration{62 * time.Second, 5 * time.Minute, 29 * time.Minute} {
		t.Run(shift.String(), func(t *testing.T) {
			a := session(0, 7, logger, false)
			b := session(shift.Milliseconds(), 8, logger, true)
			b = []model.Event{b[0], b[1], headerAt(b[1].TimeMs+1000, headerRaw), raidZone(b[1].TimeMs + 1001)}
			b = append(b, session(b[3].TimeMs+1000, 8, logger, true)[2:]...)
			for _, mode := range deathModes {
				r := deathResult(t, append(slices.Clone(a), b...), mode)
				if len(r.Runs) != 1 || len(r.Runs[0].Fights) != 2 || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want one run with both bosses", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}
