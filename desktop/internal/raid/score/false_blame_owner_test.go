package score_test

// Review round on the death owner: a qualifying carrier killing blow belongs
// to the carrier even when the victim's own avoidable spell holds the window's
// majority, and a threat reset is judged against the boss's lethal turn, not
// an earlier visit to the same player.
import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// P1 holds Miasma. P2 takes 3000 Boiling Water, then dies to P1's 500 splash
// after the grace: the death is P1's, never P2's.
func TestFalseBlameCarrierKillingBlowBeatsVictimMajority(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(4000, fbP(2), fbP(2), fbWater, 3000), fbHit(5000, fbP(1), fbP(2), fbMiasma, 500), fbDied(5010, fbP(2)))
	carrier := fbCounts(t, f, 1, true)
	fbWant(t, carrier, "carrier_splash_hits", 1)
	fbWant(t, carrier, "owned_deaths", 1)
	fbWant(t, fbCounts(t, f, 2, true), "owned_deaths", 0)
}

// The boss swings at the tank, at P1 (5000), back at the tank (8000), resets
// its threat (9000) and kills P1 at 10000. The reset is 1000 ms before the
// lethal turn: not the tank's lost boss. Without the reset it is the tank's.
func TestFalseBlameThreatResetJudgedAtLethalTurn(t *testing.T) {
	c := config(t)
	rule, ok := c.Encounter(fbGloomlurker)
	if !ok || len(rule.ThreatResetSpellIDs) == 0 || rule.ThreatResetMs == nil || *rule.ThreatResetMs < 1000 || *rule.ThreatResetMs >= 5000 {
		t.Fatal("setup: encounter threat reset rule absent or out of the probe's range")
	}
	boss := fbBoss(fbGloomlurker)
	build := func(reset bool) model.Fight {
		ev := []model.Event{fbHit(500, fbP(3), boss, 100, 50), fbHit(2000, boss, fbP(3), 0, 1000), fbHit(5000, boss, fbP(1), 0, 1000), fbHit(8000, boss, fbP(3), 0, 1000)}
		if reset {
			ev = append(ev, fbHit(9000, boss, fbP(3), rule.ThreatResetSpellIDs[0], 1000))
		}
		ev = append(ev, fbHit(10000, boss, fbP(1), 0, 1000), fbDied(10010, fbP(1)))
		for i := range ev {
			if ev[i].SpellID == 0 {
				ev[i].Stream = model.SwingLanded
			}
		}
		return fbFight(fbGloomlurker, ev...)
	}
	fbWant(t, fbCounts(t, build(true), 3, true), "owned_deaths", 0)
	fbWant(t, fbCounts(t, build(false), 3, true), "owned_deaths", 1)
}

// P3 tanks. The boss swings at P2 (6000), then kills P1 with an overkill swing
// at 9000. After it, at the same millisecond, the boss hits P3 and P1 dodges;
// P1's death line follows at 9010. Lines after the killing hit do not turn
// the boss: P1's death is not the tank's lost boss, with or without them.
func TestFalseBlameTurnCannotFollowKillingHit(t *testing.T) {
	boss := fbBoss(fbGloomlurker)
	build := func(trailing bool) model.Fight {
		kill := fbSwing(9000, boss, fbP(1))
		kill.Amount, kill.Overkill = model.Some(9000), model.Some(1000)
		ev := []model.Event{fbSwing(6000, boss, fbP(2)), kill}
		if trailing {
			ev = append(ev, fbSwing(9000, boss, fbP(3)), fbEvent(9000, model.Missed, boss, fbP(1), 0))
		}
		return fbFight(fbGloomlurker, append(ev, fbDied(9010, fbP(1)))...)
	}
	fbWant(t, fbCounts(t, build(true), 3, true), "owned_deaths", 0)
	fbWant(t, fbCounts(t, build(false), 3, true), "owned_deaths", 0)
}
