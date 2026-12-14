package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// buiden's round-2 review (acbb67f, 14 Dec), at the death rule: the unhealed
// rule never measures from the victim's corpse. Damage on it (cfg.CorpseHits)
// starts no unhealed run, and a health sample before his revival
// (cfg.Revivals) is neither a full-health reading nor a sample.

// 1. A corpse hit at 3000, a resurrection at 7100 and the only live damage
// 10 ms before the death: no unhealed stretch.
func TestUnhealedCorpseHitStartsNoRun(t *testing.T) {
	f := fight(died(2000, victim), hit(3000, boss, victim, cmSlash, 900), rezAt(7100), sample(7200, 300, 10000),
		hit(7500, boss, victim, cmOther, 300), sample(7500, 0, 10000), died(7510, victim))
	if d := lastDeath(t, f, 7510); d.Cause == model.CauseUnhealed || d.OwnerKind == model.OwnerHealers {
		t.Fatalf("cause/owner = %s/%s %v, want no healer death", d.Cause, d.OwnerKind, d.Owners)
	}
}

// 2. A never-accepted resurrection (every later sample reads 0) with no live
// damage: he stays a corpse to this death, so the corpse hit starts no run.
func TestUnhealedNeverAcceptedRezStartsNoRun(t *testing.T) {
	f := fight(died(2000, victim), hit(3000, boss, victim, cmSlash, 900), rezAt(4000), sample(4100, 0, 10000), sample(7000, 0, 10000), died(7510, victim))
	if d := lastDeath(t, f, 7510); d.Cause == model.CauseUnhealed || d.OwnerKind == model.OwnerHealers {
		t.Fatalf("cause/owner = %s/%s %v, want no healer death", d.Cause, d.OwnerKind, d.Owners)
	}
}

// 3. Control: after a real revival a long unhealed stretch is still the
// healers' death, with or without a corpse hit before the resurrection.
func TestUnhealedRealRevivalStillCharged(t *testing.T) {
	live := []model.Event{rezAt(2900), sample(3000, 5000, 10000), hit(3200, boss, victim, cmOther, 2000), sample(3200, 3000, 10000),
		hit(5000, boss, victim, cmOther, 2000), sample(5000, 1000, 10000), hit(7500, boss, victim, cmOther, 1000), died(7510, victim)}
	for _, tc := range []struct {
		name string
		ev   []model.Event
	}{
		{"no_corpse_hit", append([]model.Event{died(2000, victim)}, live...)},
		{"corpse_hit_before_the_rez", append([]model.Event{died(2000, victim), hit(2500, boss, victim, cmSlash, 900)}, live...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantDeath(t, lastDeath(t, fight(tc.ev...), 7510), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
		})
	}
}

// 4. A 0 HP sample on the corpse is no health evidence: one live sample
// remains (min_health_samples=2), so the stretch is low confidence and stays
// unresolved, suggested unhealed.
func TestUnhealedCorpseSampleIsNoEvidence(t *testing.T) {
	f := fight(died(2000, victim), sample(2500, 0, 10000), rezAt(2900), sample(3000, 5000, 10000),
		hit(3200, boss, victim, cmOther, 2000), hit(5000, boss, victim, cmOther, 2000), hit(7500, boss, victim, cmOther, 1000), died(7510, victim))
	wantDeath(t, lastDeath(t, f, 7510), model.CauseUnresolved, "low", model.OwnerUndecided, model.CauseUnhealed)
}
