package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A carrier mechanic's roles mean who can be charged: the carrier's role, as
// in the score's splash count. The victim's role does not matter.
func TestCarrierDeathRoleIsCarrierRole(t *testing.T) {
	splashDeath := func(holder model.Actor) model.Fight {
		return fight(mark(1000, holder, model.AuraApplied), sample(8000, 800, 1000), sample(9000, 500, 1000), hit(9900, holder, victim, 502, 600), died(10000, victim))
	}
	for _, tc := range []struct {
		name   string
		roles  []string
		holder model.Actor
		cause  string
	}{
		{"tank_carrier_roles_dps", []string{"dps"}, tank, model.CauseUnresolved},
		{"tank_carrier_roles_tank", []string{"tank"}, tank, model.CauseAvoidable},
		{"own_pulse_roles_dps", []string{"dps"}, victim, model.CauseUnavoidable},
		{"own_pulse_roles_tank", []string{"tank"}, victim, model.CauseUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := carrierConfig(3000)
			c.Encounters.Encounters[0].Mechanics[0].Roles = tc.roles
			d := forChronologicalVictim(t, splashDeath(tc.holder), c)
			switch tc.cause {
			case model.CauseAvoidable:
				wantDeath(t, d, tc.cause, "high", model.OwnerPlayer, "", tc.holder.Name)
			case model.CauseUnavoidable:
				wantDeath(t, d, tc.cause, "high", model.OwnerNobody, "")
			default:
				wantDeath(t, d, tc.cause, "low", model.OwnerUndecided, "")
			}
		})
	}
}

// The per-application cap limits the splash points, not the death: a
// killing splash after the cap is still the carrier's.
func TestCarrierDeathAfterCap(t *testing.T) {
	c := carrierConfig(3000)
	c.Encounters.Encounters[0].Mechanics[0].MaxChargePerApplication = ptr(1)
	f := fight(mark(1000, other, model.AuraApplied), sample(8000, 800, 1000), hit(9000, other, victim, 502, 300), sample(9500, 500, 1000), hit(9900, other, victim, 502, 600), died(10000, victim))
	wantDeath(t, forChronologicalVictim(t, f, c), model.CauseAvoidable, "high", model.OwnerPlayer, "", other.Name)
}

// A resurrection whose next health sample of the tank reads 0 does not make
// him alive: he cannot have lost the boss. Confirmed by a positive sample,
// the same death is his, once he has been up without a hit for longer than the
// gap (scoring 1.12.0: the gap starts at the revival).
func TestLostBossContradictedResurrection(t *testing.T) {
	tankSample := func(at, hp int64) model.Event {
		return model.Event{TimeMs: at, InfoUnit: tank.ID, HP: model.Some(hp), HPMax: model.Some(1000)}
	}
	for _, tc := range []struct {
		name string
		hp   int64
		last int64 // the live holder swing, before his death 500 ms later (0: he died at 500, the swing is at 8000)
		lost bool
	}{{"contradicted", 0, 0, false}, {"confirmed", 900, 0, true}, {"contradicted_after_live_swing", 0, 7000, false}, {"confirmed_after_live_swing", 900, 7000, false},
		{"contradicted_long_idle", 0, 3000, false}, {"confirmed_long_idle", 900, 3000, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := meleeDeath()
			f.Events = append(f.Events, died(500, tank), res(600, tank), tankSample(700, tc.hp), swing(8000, boss, tank, 1))
			if tc.last != 0 {
				// A live swing is the holder; aliveBefore (cfg.Revivals) then
				// decides whether he was still up at the turn.
				f.Events = append(meleeDeath().Events, swing(tc.last, boss, tank, 1), died(tc.last+500, tank), res(tc.last+600, tank), tankSample(tc.last+700, tc.hp))
			}
			d := forChronologicalVictim(t, f, config())
			if !tc.lost {
				wantDeath(t, d, model.CauseUnresolved, "low", model.OwnerUndecided, "")
			} else {
				wantDeath(t, d, model.CauseLostBoss, "high", model.OwnerPlayer, "", tank.Name)
			}
		})
	}
}
