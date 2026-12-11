package fights

import (
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Review of #166 (item 2): a pet's saved owner is cleared when a later
// advanced block for the same unit names a non-player owner (the zero GUID
// or a creature). Session A's pet line names A's logger; after B's (no
// player in common) header and zone line, the same pet's line names a
// non-player owner: it names nobody, so B reads as alone (two runs, each
// with its death). Before the fix the stale owner confirmed the join.
// Controls: B's player as the owner (a stranger) splits; A's player as the
// owner again joins.
func TestReloadPetOwnerClearedByNonPlayerOwner(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := map[string]model.Actor{
		logger.ID: loggerPlayer("Evan-Oak-PvP-EU"),
		alia.ID:   groupPlayer("Cara-Reed-PvP-EU"),
		bram.ID:   groupPlayer("Dane-Fern-PvP-EU"),
	}
	for _, tc := range []struct {
		name, owner string
		runs        int
	}{
		{"zero-owner", "0000000000000000", 2},
		{"creature-owner", giant.ID, 2},
		{"control-stranger-owner", other[logger.ID].ID, 2},
		{"control-run-owner", logger.ID, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := session(0, 7, logger, false)
			a = append(a, petLine(a[len(a)-1].TimeMs+50, strangerPet, logger.ID))
			b := recast(session((5 * time.Minute).Milliseconds(), 8, logger, true), other)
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
