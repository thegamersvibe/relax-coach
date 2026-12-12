package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// E7: an avoidable death needs an admitted hit of the mechanic's spell on the
// victim inside the death window: with reaction_ms the first hit of a stay
// is the warning; with exempt_aura the dip right after the aura's removal is
// free. Otherwise later rules decide.
func TestAvoidableDeathNeedsAdmittedHit(t *testing.T) {
	ms := func(v int64) *int64 { return &v }
	aura := func(at int64, k model.Kind) model.Event {
		return modeltest.At(at).Src(boss).Dst(victim).Spell(701, "Washable").Aura(k, "DEBUFF").Build()
	}
	t.Run("reaction_first_hit", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].ReactionMs = ms(2000)
		wantDeath(t, forChronologicalVictim(t, quickDeath(), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("reaction_stayed", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].ReactionMs = ms(2000)
		f := fight(sample(8000, 800, 1000), hit(8500, boss, victim, 81, 100), sample(9000, 500, 1000), hit(9900, boss, victim, 81, 100), died(10000, victim))
		wantDeath(t, forChronologicalVictim(t, f, c), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
	t.Run("reaction_too_slow", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].ReactionMs = ms(1000)
		f := fight(sample(8000, 800, 1000), hit(8500, boss, victim, 81, 100), sample(9000, 500, 1000), hit(9900, boss, victim, 81, 100), died(10000, victim))
		wantDeath(t, forChronologicalVictim(t, f, c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("reaction_admitted_before_window", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].ReactionMs = ms(2000)
		// The stay at 1-2.5 s ended before the death window; the hit at 29.9 s
		// starts a new stay.
		f := fight(hit(1000, boss, victim, 81, 1), hit(2500, boss, victim, 81, 1), sample(28000, 800, 1000), sample(29000, 500, 1000), hit(29900, boss, victim, 81, 100), died(30000, victim))
		wantDeath(t, forChronologicalVictim(t, f, c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("exempt_dip", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].ExemptAura, c.Encounters.Encounters[0].Mechanics[0].ExemptAfterMs = 701, ms(1500)
		f := fight(aura(2000, model.AuraApplied), sample(8000, 800, 1000), sample(9000, 500, 1000), aura(9000, model.AuraRemoved), hit(9900, boss, victim, 81, 100), died(10000, victim))
		wantDeath(t, forChronologicalVictim(t, f, c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("exempt_stayed", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].ExemptAura, c.Encounters.Encounters[0].Mechanics[0].ExemptAfterMs = 701, ms(1500)
		f := fight(aura(2000, model.AuraApplied), aura(8000, model.AuraRemoved), sample(8000, 800, 1000), sample(9000, 500, 1000), hit(9900, boss, victim, 81, 100), died(10000, victim))
		wantDeath(t, forChronologicalVictim(t, f, c), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
}
