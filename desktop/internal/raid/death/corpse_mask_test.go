package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// buiden's review of 2825af4 (13 Dec), at the death rule: a hit on the
// victim's corpse (cfg.CorpseHits, built on the effective revivals of
// cfg.Revivals) is left out of the avoidable rule everywhere, for every
// mechanic: candidate selection (killing blow and the spell-majority total)
// and the admitted check.
const (
	cmWater = 601 // has admission fields (an exempt aura nobody holds)
	cmSlash = 602 // no reaction, exemption or lock fields
	cmPool  = 603 // reaction window: the first hit of a stay is the warning
	cmOther = 699 // no mechanic
)

func corpseMaskConfig() cfg.Config {
	c := config()
	zero, reaction := int64(0), int64(2000)
	c.Encounters.Encounters = []cfg.EncounterRule{{ID: 71, Mechanics: []cfg.Mechanic{
		{ID: "water", Spell: cfg.Spell{ID: cmWater}, Avoidable: true, ExemptAura: 777, ExemptAfterMs: &zero},
		{ID: "slash", Spell: cfg.Spell{ID: cmSlash}, Avoidable: true},
		{ID: "pool", Spell: cfg.Spell{ID: cmPool}, Avoidable: true, ReactionMs: &reaction},
	}}}
	return c
}

// lastDeath is the victim's death at the given time.
func lastDeath(t *testing.T, f model.Fight, at int64) model.Death {
	t.Helper()
	ds, _, _ := review(t, f, 100000, corpseMaskConfig())
	for _, d := range ds {
		if d.Player.ID == victim.ID && d.TimeMs == at {
			return d
		}
	}
	t.Fatalf("no death of the victim at %d in %v", at, ds)
	return model.Death{}
}
func rezAt(at int64) model.Event {
	e := modeltest.At(at).Src(healer).Dst(victim).Spell(20748, "Synthetic resurrection").Build()
	e.Kind = model.Resurrect
	return e
}

// 1. A field mechanic: the corpse hit leaves the majority total, so the live
// hit holds the majority and the death is his (as without the corpse hit).
func TestCorpseMaskLeavesTheMajorityTotal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		corpse model.Event
	}{
		{"same_spell_on_the_corpse", hit(4000, boss, victim, cmWater, 900)},
		{"other_spell_on_the_corpse", hit(4000, boss, victim, cmOther, 2000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fight(sample(500, 1000, 1000), sample(600, 1000, 1000), died(2000, victim), tc.corpse, rezAt(4100), sample(4200, 1200, 10000),
				hit(4900, boss, victim, cmWater, 900), hit(5000, boss, victim, cmOther, 300), died(5010, victim))
			d := lastDeath(t, f, 5010)
			if d.Cause != model.CauseAvoidable || d.OwnerKind != model.OwnerPlayer {
				t.Fatalf("cause/owner = %s/%s, want avoidable/player", d.Cause, d.OwnerKind)
			}
		})
	}
}

// 2. A mechanic with no admission fields: a corpse hit owns no death,
// neither as the majority spell nor as the killing blow of a death line on
// the corpse (a never-accepted resurrection).
func TestCorpseMaskHoldsForAFieldlessMechanic(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   []model.Event
		at   int64
	}{
		{"majority_from_the_corpse", []model.Event{died(2000, victim), hit(4000, boss, victim, cmSlash, 900), rezAt(4100), sample(4200, 300, 10000), hit(5000, boss, victim, cmOther, 300), died(5010, victim)}, 5010},
		{"killing_blow_on_the_corpse", []model.Event{died(2000, victim), rezAt(4100), sample(4200, 0, 10000), hit(4500, boss, victim, cmSlash, 900), died(4510, victim)}, 4510},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := lastDeath(t, fight(tc.ev...), tc.at)
			if d.Cause == model.CauseAvoidable {
				t.Fatalf("cause/owner = %s/%s %v, want not avoidable", d.Cause, d.OwnerKind, d.Owners)
			}
		})
	}
}

// 3. The corpse ends at the effective revival (his first positive sample
// after a contradicted resurrection), not at the RESURRECT line: the 4300
// pool tick is on the corpse, so it is no warning and the 4900 tick does
// not own the death.
func TestCorpseMaskEndsAtTheEffectiveRevival(t *testing.T) {
	f := fight(died(2000, victim), rezAt(4100), sample(4200, 0, 10000), hit(4300, boss, victim, cmPool, 900), sample(4800, 900, 10000),
		hit(4900, boss, victim, cmPool, 900), died(4910, victim))
	if d := lastDeath(t, f, 4910); d.Cause == model.CauseAvoidable {
		t.Fatalf("cause/owner = %s/%s %v, want not avoidable", d.Cause, d.OwnerKind, d.Owners)
	}
}

// مانع r3 (ported from his probe): the majority spell's representative comes
// from the same masked lines. A sourced corpse line of the live-majority
// spell must not become the representative and charge the victim when the
// live majority hits are unsourced (no charge without the corpse line).
func TestCorpseMaskRepresentativeCreatesNoCharge(t *testing.T) {
	live := modeltest.At(4000).Dst(victim).Spell(cmSlash, "Synthetic ability").Damage(900, -1).Build()
	base := []model.Event{died(2000, victim)}
	tail := []model.Event{rezAt(3500), sample(3600, 3000, 10000), live, hit(4500, boss, victim, cmOther, 100), died(4510, victim)}
	control := lastDeath(t, fight(append(append([]model.Event{}, base...), tail...)...), 4510)
	if control.Cause == model.CauseAvoidable {
		t.Fatalf("control (no corpse line) is already avoidable")
	}
	withCorpse := append(append(append([]model.Event{}, base...), hit(3000, boss, victim, cmSlash, 500)), tail...)
	if d := lastDeath(t, fight(withCorpse...), 4510); d.Cause == model.CauseAvoidable {
		t.Fatalf("a corpse line charged the death: %s/%s %v (without it %s/%s)", d.Cause, d.OwnerKind, d.Owners, control.Cause, control.OwnerKind)
	}
}

// The reverse direction: an unsourced corpse line of the live-majority
// mechanic must not become the representative and, by its empty source,
// skip the charge the live hits earn.
func TestCorpseMaskMajorityRepresentativeIgnoresCorpse(t *testing.T) {
	unsourced := modeltest.At(3000).Dst(victim).Spell(cmSlash, "Synthetic ability").Damage(500, -1).Build()
	base := []model.Event{died(2000, victim)}
	tail := []model.Event{rezAt(3500), sample(3600, 3000, 10000), hit(4000, boss, victim, cmSlash, 900), hit(4500, boss, victim, cmOther, 100), died(4510, victim)}
	control := lastDeath(t, fight(append(append([]model.Event{}, base...), tail...)...), 4510)
	if control.Cause != model.CauseAvoidable {
		t.Fatalf("control (no corpse line): cause %s, want avoidable", control.Cause)
	}
	withCorpse := append(append(append([]model.Event{}, base...), unsourced), tail...)
	if d := lastDeath(t, fight(withCorpse...), 4510); d.Cause != model.CauseAvoidable {
		t.Fatalf("corpse line changed the verdict: cause/owner %s/%s, want avoidable/player as without it", d.Cause, d.OwnerKind)
	}
}
