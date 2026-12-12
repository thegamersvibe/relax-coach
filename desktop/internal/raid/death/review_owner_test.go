package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A qualifying carrier killing blow is the carrier's even when the victim's
// own avoidable spell holds the window's majority.
func TestCarrierKillingBlowBeatsVictimMajority(t *testing.T) {
	c := carrierConfig(3000)
	c.Encounters.Encounters[0].Mechanics = append(c.Encounters.Encounters[0].Mechanics, cfg.Mechanic{ID: "synthetic", Spell: cfg.Spell{ID: 600}, Avoidable: true, AffectedPlayers: "display only", ValidResponse: "display only"})
	f := fight(mark(1000, other, model.AuraApplied), hit(5000, boss, victim, 600, 3000), sample(8000, 800, 1000), hit(9900, other, victim, 502, 500), died(10000, victim))
	wantDeath(t, forChronologicalVictim(t, f, c), model.CauseAvoidable, "high", model.OwnerPlayer, "", other.Name)
}

// The boss visits the victim (5000), goes back to the tank (8000), resets its
// threat (9000) and kills the victim (9900): the reset is judged against the
// lethal turn. A boss that bounced to another non-tank keeps the first turn.
func TestLostBossThreatResetAtLethalTurn(t *testing.T) {
	const reset int64 = 555
	withRule := config()
	withRule.Encounters.Encounters = []cfg.EncounterRule{{ID: 71, ThreatResetSpellIDs: []int64{reset}, ThreatResetMs: ptr(3000)}}
	build := func(back model.Actor) model.Fight {
		return fight(hit(500, tank, boss, 91, 1), swing(2000, boss, tank, 1), swing(5000, boss, victim, 1), swing(8000, boss, back, 1), hit(9000, boss, back, reset, 1), swing(9900, boss, victim, 1), died(10000, victim))
	}
	wantDeath(t, forChronologicalVictim(t, build(tank), withRule), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	wantDeath(t, forChronologicalVictim(t, build(tank), config()), model.CauseLostBoss, "high", model.OwnerPlayer, "", tank.Name)
	wantDeath(t, forChronologicalVictim(t, build(other), withRule), model.CauseLostBoss, "high", model.OwnerPlayer, "", tank.Name)
}

// The boss swings at another dps (6000), then kills the victim (9000). Lines
// logged after the killing hit, a boss swing on the tank and the victim's
// dodge, do not make a later lethal turn: the turn is the killing hit and the
// holder is the other dps, so the tank did not lose the boss.
func TestLostBossTurnCannotFollowKillingHit(t *testing.T) {
	build := func(trailing bool) model.Fight {
		ev := []model.Event{hit(500, tank, boss, 91, 1), swing(2000, boss, tank, 1), swing(6000, boss, other, 1), swing(9000, boss, victim, 100)}
		if trailing {
			ev = append(ev, swing(9000, boss, tank, 1), model.Event{TimeMs: 9000, Kind: model.Missed, Src: boss, Dst: victim})
		}
		return fight(append(ev, died(9010, victim))...)
	}
	wantDeath(t, forChronologicalVictim(t, build(true), config()), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	wantDeath(t, forChronologicalVictim(t, build(false), config()), model.CauseUnresolved, "low", model.OwnerUndecided, "")
}
