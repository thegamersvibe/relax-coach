package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// B1 one_per_source and the death rule. T2.2: when the killing blow is the
// second contact of the same unit (the same boulder) the hit is not
// admitted, so the avoidable rule does not own the death and the next rule
// decides. A second unit's hit as the killing blow still owns it, and
// without the flag the same fight is owned as before.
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
		wantDeath(t, run(t, true, boss), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	})
	t.Run("second_unit", func(t *testing.T) {
		wantDeath(t, run(t, true, boulder2), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
	t.Run("flag_off", func(t *testing.T) {
		wantDeath(t, run(t, false, boss), model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
	})
}
