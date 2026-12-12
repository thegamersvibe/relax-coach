package score_test

// Recheck of the avoidable false-blame fixes: aura and stun evidence that
// arrives as a REFRESH or in the pull-start snapshot (COMBATANT_INFO), splash
// on a player who is already dead, and a death right after a boss threat
// reset. Synthetic fixtures (P1-P6) with the shipped rules.
import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const fbGloomlurker int64 = 3338

// A Piercing Wail stun known only through a REFRESH still locks the player:
// no avoidable damage, no splash charge and no owned death.
func TestFalseBlameRecheckLockRefreshIsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		who     int
		spell   int64
		carrier bool
	}{
		{"pool", 1, fbPool, false}, {"water", 1, fbWater, false},
		{"carrier_locked", 1, fbMiasma, true}, {"victim_locked", 2, fbMiasma, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := []model.Event{fbAura(1000, model.AuraRefresh, fbP(tc.who), fbWail)}
			if tc.carrier {
				ev = append(ev, fbAura(500, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(6000, fbP(1), fbP(2), tc.spell, 361), fbDied(6010, fbP(2)))
			} else {
				ev = append(ev, fbHit(2000, fbBoss(fbGharalis), fbP(1), tc.spell, 900), fbHit(3000, fbBoss(fbGharalis), fbP(1), tc.spell, 900), fbDied(3010, fbP(1)))
			}
			p := fbCounts(t, fbFight(fbGharalis, ev...), 1, true)
			fbWant(t, p, "avoidable_damage", 0)
			fbWant(t, p, "carrier_splash_hits", 0)
			fbWant(t, p, "owned_deaths", 0)
		})
	}
}

// A stun held at the pull (snapshot only, no APPLY) locks the player too.
func TestFalseBlameRecheckSnapshotLockIsEvidence(t *testing.T) {
	f := fbFight(fbGharalis, fbHit(1000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbHit(2000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbDied(2010, fbP(1)))
	f.Combatants = []model.Combatant{{PlayerID: fbP(1).ID, Auras: []model.Aura{{SpellID: fbWail}}}}
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 0)
	fbWant(t, p, "owned_deaths", 0)
}

// Miasma held at the pull (snapshot only): the dip that washes it off is free.
func TestFalseBlameSnapshotMiasmaDipIsFree(t *testing.T) {
	f := fbFight(fbGharalis, fbHit(1000, fbP(1), fbP(1), fbWater, 3093), fbDied(1010, fbP(1)))
	f.Combatants = []model.Combatant{{PlayerID: fbP(1).ID, Auras: []model.Aura{{SpellID: fbMiasmaAura}}}}
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 0)
	fbWant(t, p, "owned_deaths", 0)
}

// A Miasma REFRESH proves the aura is held: the dip is free.
func TestFalseBlameRefreshProvesExemptAura(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraRefresh, fbP(1), fbMiasmaAura), fbHit(2000, fbP(1), fbP(1), fbWater, 3093))
	fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 0)
}

// A pulse that lands on a player who is already dead is not a splash charge.
func TestFalseBlameDeadVictimDoesNotConsumeSplashCap(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbDied(2000, fbP(2)), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361))
	fbWant(t, fbCounts(t, f, 1, false), "carrier_splash_hits", 0)
}

// Right after a boss threat reset (the encounter's threat_reset_spell_ids),
// a DPS killed by boss melee is not the tank's lost boss. Without the reset
// the same death is the tank's.
func TestFalseBlameThreatResetDeathDoesNotBlameTank(t *testing.T) {
	c := config(t)
	rule, ok := c.Encounter(fbGloomlurker)
	if !ok || len(rule.ThreatResetSpellIDs) == 0 || rule.ThreatResetMs == nil || *rule.ThreatResetMs < 1000 {
		t.Fatal("setup: encounter threat reset rule absent")
	}
	boss := fbBoss(fbGloomlurker)
	build := func(reset bool) model.Fight {
		ev := []model.Event{fbHit(5000, fbP(3), boss, 100, 50), fbHit(10000, boss, fbP(3), 0, 1000)}
		if reset {
			ev = append(ev, fbHit(11000, boss, fbP(3), rule.ThreatResetSpellIDs[0], 1000))
		}
		ev = append(ev, fbHit(12000, boss, fbP(1), 0, 1000), fbDied(12010, fbP(1)))
		for i := range ev {
			if ev[i].SpellID == 0 {
				ev[i].Stream = model.SwingLanded
			}
		}
		return fbFight(fbGloomlurker, ev...)
	}
	f := build(true)
	fbWant(t, fbCounts(t, f, 3, true), "owned_deaths", 0)
	fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", 0)
	fbWant(t, fbCounts(t, build(false), 3, true), "owned_deaths", 1)
}
