package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func carrierConfig(grace int64) cfg.Config {
	c := config()
	linger := int64(100)
	c.Encounters.Encounters = []cfg.EncounterRule{{ID: 71, Mechanics: []cfg.Mechanic{{ID: "synthetic-carrier", Spell: cfg.Spell{ID: 502}, Charge: cfg.ChargeCarrier, CarrierAura: 501, CarrierSpellIDs: []int64{502}, GraceMs: &grace, LingerMs: &linger, AffectedPlayers: "display only", ValidResponse: "display only"}}}}
	return c
}

func mark(at int64, who model.Actor, k model.Kind) model.Event {
	return modeltest.At(at).Src(boss).Dst(who).Spell(501, "Mark").Aura(k, "DEBUFF").Build()
}

// E1b death rule: the carrier's own killing splash is unavoidable; a killing
// splash on anyone else is owned by its holding source once the grace has
// passed; a boss-sourced splash is never moved to a holder.
func TestCarrierDeathOwnership(t *testing.T) {
	splashDeath := func(src, holder model.Actor, applied int64, extra ...model.Event) model.Fight {
		ev := []model.Event{mark(applied, holder, model.AuraApplied), sample(8000, 800, 1000), sample(9000, 500, 1000)}
		ev = append(ev, extra...)
		return fight(append(ev, hit(9900, src, victim, 502, 600), died(10000, victim))...)
	}
	c := carrierConfig(3000)
	t.Run("own", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(boss, victim, 1000), c), model.CauseUnavoidable, "high", model.OwnerNobody, "")
	})
	t.Run("carrier_source", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(other, other, 1000), c), model.CauseAvoidable, "high", model.OwnerPlayer, "", other.Name)
	})
	t.Run("boss_source_no_fallback", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(boss, other, 1000), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("within_grace", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(other, other, 8000), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("two_holders", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(boss, other, 1000, mark(1000, tank, model.AuraApplied)), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("removed_long_before", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(other, other, 1000, mark(9700, other, model.AuraRemoved)), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("removed_within_linger", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(other, other, 1000, mark(9850, other, model.AuraRemoved)), c), model.CauseAvoidable, "high", model.OwnerPlayer, "", other.Name)
	})
	t.Run("other_spell", func(t *testing.T) {
		f := fight(mark(1000, other, model.AuraApplied), sample(8000, 800, 1000), sample(9000, 500, 1000), hit(9900, other, victim, 503, 600), died(10000, victim))
		wantDeath(t, forChronologicalVictim(t, f, c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("role_not_listed", func(t *testing.T) {
		c := carrierConfig(3000)
		c.Encounters.Encounters[0].Mechanics[0].Roles = []string{"tank"}
		wantDeath(t, forChronologicalVictim(t, splashDeath(other, other, 1000), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("not_configured", func(t *testing.T) {
		wantDeath(t, forChronologicalVictim(t, splashDeath(other, other, 1000), config()), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
}
