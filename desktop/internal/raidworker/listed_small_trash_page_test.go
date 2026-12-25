package raidworker

// Synthetic logs only: no real log data or identities.

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A guarded small run of a listed raid (Molten Core zone-in, one
// three-player boss) scores none of its trash: trash in which the only
// player is flagged 0x518 (no group affiliation, no COMBATANT_INFO) has no
// size evidence, and the size-0 listed answer must not admit it. The desktop
// page has no player-fight score rows, as with the map unlisted.
func TestGuardedSmallRunTrashGetsNoListedAdmission(t *testing.T) {
	c := rules(t)
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 409, "Molten Core", 9)
	l.groupPull(30000, 700001, 409, 9, 3)
	stray := model.Actor{ID: l.p.ID, Name: l.p.Name, Flags: 0x518}
	l.actorsTrash(130000, []model.Actor{stray})
	l.actorsTrash(230000, []model.Actor{stray})
	l.zone(300000, 0, "Synthetic Town", 0)
	raw := l.b.Bytes()
	out := readListing(t, raw, c)
	for i, k := range out.kinds {
		if k == model.RunRaid {
			t.Fatalf("night %d is a raid", i)
		}
	}
	if len(out.pages) != 1 {
		t.Fatalf("pages=%d want 1", len(out.pages))
	}
	if rows := fightRows(out.pages[0]); rows != 0 {
		t.Fatalf("player-fight-score-rows=%d want 0", rows)
	}
	unlisted := readListing(t, raw, listingRules(t, 409, "Molten Core", false))
	if len(unlisted.pages) != 1 || fightRows(unlisted.pages[0]) != 0 {
		t.Fatalf("control: unlisted map scored %d rows", fightRows(unlisted.pages[0]))
	}
}
