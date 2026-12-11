package fights

import (
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// petLine is a fight line of pet against the boss. With owner set, its
// advanced block describes the pet and names owner (the logged owner field).
func petLine(ms int64, pet model.Actor, owner string) model.Event {
	b := modeltest.At(ms).Src(pet).Dst(giant).Damage(100, -1)
	if owner != "" {
		b = b.Owner(owner)
		e := b.Build()
		e.InfoUnit = pet.ID
		return e
	}
	return b.Build()
}

// petOnly rewrites every fight line a player sources in es to come from
// pet (no owner field) instead: a session whose players fight only through
// a pet. Combatant lines and deaths still name the players.
func petOnly(es []model.Event, pet model.Actor) []model.Event {
	out := slices.Clone(es)
	for i := range out {
		if combat(out[i]) && player(out[i].Src.ID) {
			out[i].Src = pet
		}
	}
	return out
}

var strangerPet = model.Actor{ID: "Pet-0-0-0-9-800004-00000002", Name: "Invented Wolf", Flags: 0x1111}

// Review repro (#154 r6, item 2): the first session ends in the instance;
// another session (no player in common) comes 5 minutes later in the same
// instance and its players fight only through a pet. Its combatant lines
// and its death name players the run never named, and the pet's lines
// name no owner, or one the run never named: that is no evidence of the
// same raid, so the two read as alone (main before #154 kept them apart; at
// #154 the next zone line confirmed the join and one night held both).
func TestReloadWithPetOnlyStrangerSplits(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := map[string]model.Actor{
		logger.ID: loggerPlayer("Evan-Oak-PvP-EU"),
		alia.ID:   groupPlayer("Cara-Reed-PvP-EU"),
		bram.ID:   groupPlayer("Dane-Fern-PvP-EU"),
	}
	for _, kind := range []string{"no-owner", "stranger-owner", "pet-lines-only"} {
		t.Run(kind, func(t *testing.T) {
			a := session(0, 7, logger, false)
			b := petOnly(recast(session((5*time.Minute).Milliseconds(), 8, logger, true), other), strangerPet)
			switch kind {
			case "stranger-owner":
				b = slices.Insert(b, 2, petLine(b[1].TimeMs+1, strangerPet, other[logger.ID].ID))
			case "pet-lines-only": // no combatant line, no death: no player named at all
				b = slices.DeleteFunc(b, func(e model.Event) bool { return e.Kind == model.CombatantInfo || e.IsDeath() })
			}
			aDeath, bDeath := sessionDeath(a), sessionDeath(b)
			for _, mode := range deathModes {
				alone := append(summarize(deathResult(t, a, mode), aDeath), summarize(deathResult(t, b, mode), bDeath)...)
				r := deathResult(t, append(slices.Clone(a), b...), mode)
				got := summarize(r, aDeath, bDeath)
				if len(alone) != 2 || !slices.EqualFunc(got, alone, func(x, y runSummary) bool {
					return x.night == y.night && x.start == y.start && x.death == y.death && slices.Equal(x.fights, y.fights)
				}) {
					t.Fatalf("%s: runs %v want each session as read alone %v", mode, got, alone)
				}
			}
		})
	}
}

// Controls: a pet line confirms the /reload through its owner. The first
// line after the zone line back is a pet whose owner is a run player, and
// the session's other lines name only players the run never named: one run
// with both bosses. The owner comes from the pet line's advanced block, or
// from a line of the run before the /reload that named the pet's owner.
func TestReloadConfirmedByRunPlayersPet(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := map[string]model.Actor{
		logger.ID: loggerPlayer("Evan-Oak-PvP-EU"),
		alia.ID:   groupPlayer("Cara-Reed-PvP-EU"),
		bram.ID:   groupPlayer("Dane-Fern-PvP-EU"),
	}
	wolf := model.Actor{ID: "Pet-0-0-0-9-800004-00000003", Name: "Invented Hound", Flags: 0x1111}
	for _, kind := range []string{"owner-on-line", "owner-seen-in-run"} {
		t.Run(kind, func(t *testing.T) {
			a := session(0, 7, logger, false)
			b := recast(session((5*time.Minute).Milliseconds(), 8, logger, true), other)
			if kind == "owner-on-line" {
				b = slices.Insert(b, 2, petLine(b[1].TimeMs+1, wolf, logger.ID))
			} else {
				a = slices.Insert(a, 3, petLine(a[2].TimeMs+1, wolf, logger.ID))
				b = slices.Insert(b, 2, petLine(b[1].TimeMs+1, wolf, ""))
			}
			for _, mode := range deathModes {
				r := deathResult(t, append(slices.Clone(a), b...), mode)
				if len(r.Runs) != 1 || len(r.Runs[0].Fights) < 2 {
					t.Fatalf("%s: runs=%d want one run with both bosses", mode, len(r.Runs))
				}
			}
		})
	}
}

// Unconfirmed at the end of the window means another session: a /reload
// whose zone line back is followed by no player line before the log ends
// ends the run at the header (before #154's follow-up it joined).
func TestReloadUnconfirmedAtEndOfLogSplits(t *testing.T) {
	a := session(0, 7, loggerPlayer("Dara-Stone-PvP-EU"), false)
	at := a[len(a)-1].TimeMs + 60000
	es := append(slices.Clone(a), headerAt(at, headerRaw), raidZone(at+1), modeltest.At(at+2).Src(giant).Dst(giant).Damage(1, -1).Build())
	for _, mode := range deathModes {
		r := deathResult(t, es, mode)
		if len(r.Runs) == 0 || r.Runs[0].EndMs != at {
			t.Fatalf("%s: runs=%d ends=%v want the first run ending at the header %d", mode, len(r.Runs), runEnds(r), at)
		}
	}
}

// Pin (#154 r6, non-blocking): the same logger's /reload, then a line
// naming a new member only (another player the run never named), then,
// more than PullGapMs later, a line naming only a pet and the boss, then the
// next boss with the run's players. When the pet line's owner field names
// the logger, the pet confirms the same raid: one run. Without an owner the
// window runs out on the new member and the run ends at the header (two
// runs, as on main before #154): a known limit, not loosened here.
func TestReloadNewMemberThenRosterPet(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	wolf := model.Actor{ID: "Pet-0-0-0-9-800004-00000004", Name: "Invented Cat", Flags: 0x1111}
	for _, tc := range []struct {
		owner string
		runs  int
	}{{logger.ID, 1}, {"", 2}} {
		t.Run(map[bool]string{true: "owner-logger", false: "no-owner"}[tc.owner != ""], func(t *testing.T) {
			a := session(0, 7, logger, false)
			at := a[len(a)-1].TimeMs + 60000
			es := append(slices.Clone(a), headerAt(at, headerRaw), raidZone(at+1),
				modeltest.At(at+2).Src(groupPlayer("Gale-Moss-PvP-EU")).Dst(giant).Damage(100, -1).Build(),
				petLine(at+10003, wolf, tc.owner))
			es = append(es, instanceBoss(8, at+21000, 43, 20)...)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) != tc.runs {
					t.Fatalf("%s: runs=%d ends=%v want %d", mode, len(r.Runs), runEnds(r), tc.runs)
				}
			}
		})
	}
}
