package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// B1 one_per_source and the death rule. Scoring 1.12.0, fix 4 (turns 1.10.7's
// T2.2 around, for deaths only): when the killing blow is the second contact
// of the same unit (the same boulder) the death is still the player's, while
// the damage charge stays at one hit per unit. A second unit's hit as the
// killing blow owns it too, and without the flag the same fight is owned as
// before. A majority spell that did not land the killing blow still counts
// one hit per unit.
func TestAvoidableDeathOnePerSource(t *testing.T) {
	boulder2 := hostile("Synthetic boulder", 72)
	run := func(t *testing.T, flag bool, second model.Actor) model.Death {
		t.Helper()
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].OnePerSource = flag
		f := fight(sample(8000, 800, 1000), hit(9650, boss, victim, 81, 100), sample(9700, 500, 1000), hit(9900, second, victim, 81, 500), died(10000, victim))
		return forChronologicalVictim(t, f, c)
	}
	t.Run("same_unit_second_contact", func(t *testing.T) {
		wantDeath(t, run(t, true, boss), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
	t.Run("damage_charge_stays_single", func(t *testing.T) {
		m := cfg.Mechanic{ID: "boulder", Spell: cfg.Spell{ID: 81}, Avoidable: true, OnePerSource: true}
		hits := cfg.AvoidableHits([]model.Event{hit(9650, boss, victim, 81, 100), hit(9900, boss, victim, 81, 500)}, m, nil)
		if len(hits) != 1 || !hits[0] {
			t.Fatalf("damage charge: hits %v, want only the first contact", hits)
		}
	})
	t.Run("majority_keeps_one_per_unit", func(t *testing.T) {
		c := config()
		mechanic(&c, 81)
		c.Encounters.Encounters[0].Mechanics[0].OnePerSource = true
		f := fight(sample(8000, 900, 1000), hit(9000, boss, victim, 81, 100), hit(9200, boss, victim, 81, 500), hit(9900, boss, victim, 82, 300), died(10000, victim))
		if d := forChronologicalVictim(t, f, c); d.Cause == model.CauseAvoidable {
			t.Fatalf("cause=%q: 100 of 900 is no majority", d.Cause)
		}
	})
	t.Run("second_unit", func(t *testing.T) {
		wantDeath(t, run(t, true, boulder2), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
	t.Run("flag_off", func(t *testing.T) {
		wantDeath(t, run(t, false, boss), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
}
