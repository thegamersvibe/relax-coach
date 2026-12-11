package fights

import (
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Pre-review of #166 (A3): a pet's owner reaches a player through a summon
// or through a chain of owners. Run A's logger summons the pet (or owns
// its parent pet, which the pet's advanced block names as owner); after
// the /reload only that pet fights (with no owner field, or naming the
// parent): it names the logger, so the join is confirmed (one run).
// Control: with no link to the logger, the pet names nobody and B's
// strangers split it.
func TestReloadSummonedPetConfirms(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := map[string]model.Actor{
		logger.ID: loggerPlayer("Evan-Oak-PvP-EU"),
		alia.ID:   groupPlayer("Cara-Reed-PvP-EU"),
		bram.ID:   groupPlayer("Dane-Fern-PvP-EU"),
	}
	parent := model.Actor{ID: "Pet-0-0-0-9-800006-00000023", Name: "Invented Parent", Flags: 0x1111}
	for _, tc := range []struct {
		name  string
		link  func(ms int64) model.Event
		owner string
		runs  int
	}{
		{"summon", func(ms int64) model.Event {
			return model.Event{TimeMs: ms, Kind: model.Summon, Src: logger, Dst: strangerPet}
		}, "", 1},
		{"chain", func(ms int64) model.Event { return petLine(ms, parent, logger.ID) }, parent.ID, 1},
		{"control-no-link", func(ms int64) model.Event { return petLine(ms, parent, logger.ID) }, "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := session(0, 7, logger, false)
			a = append(a, tc.link(a[len(a)-1].TimeMs+50))
			b := recast(session((5*time.Minute).Milliseconds(), 8, logger, true), other)
			b = slices.Insert(b, 3, petLine(b[2].TimeMs, strangerPet, tc.owner))
			for _, mode := range deathModes {
				r := deathResult(t, append(slices.Clone(a), b...), mode)
				if len(r.Runs) != tc.runs || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want %d", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, tc.runs)
				}
			}
		})
	}
}

// Pre-review of #166 (A4): a pet's owner link ends with its run, as the
// run's actor index does. Run 1's pet is owned by its logger; run 1 exits
// and, 40 minutes later, another raid (run 2) fights with that pet naming
// no owner; five minutes after run 2, with no exit, a /reload and run 1's
// players pull. Run 2's lines
// never named them, so the pull is another session: three runs. A link
// kept from run 1 would put its logger in run 2's roster and join them.
func TestReloadOwnerEndsWithItsRun(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := map[string]model.Actor{
		logger.ID: loggerPlayer("Evan-Oak-PvP-EU"),
		alia.ID:   groupPlayer("Cara-Reed-PvP-EU"),
		bram.ID:   groupPlayer("Dane-Fern-PvP-EU"),
	}
	a := session(0, 7, logger, false)
	last := a[len(a)-1].TimeMs
	a = append(a, petLine(last+50, strangerPet, logger.ID), outdoorZone(last+100, 0, 0))
	b := recast(session((40*time.Minute).Milliseconds(), 8, logger, false), other)
	b = slices.Insert(b, 3, petLine(b[2].TimeMs, strangerPet, ""))
	c := session(b[len(b)-1].TimeMs+(5*time.Minute).Milliseconds(), 9, logger, true)
	es := append(append(slices.Clone(a), b...), c...)
	for _, mode := range deathModes {
		r := deathResult(t, es, mode)
		if len(r.Runs) != 3 || r.PlayerDeathsOutsideRuns != 0 {
			t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want 3", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns)
		}
	}
}
