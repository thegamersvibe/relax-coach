package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.12.0, fix 3 at the death: the aura is removed 1 ms before the
// lethal tick, after the full warning. The tick owns the death. Control: a
// removal 500 ms before the hit makes it a first contact, and free.
func TestAvoidableDeathLastTick(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removed int64
		charged bool
	}{{"with_the_tick", 9899, true}, {"long_before", 9400, false}} {
		t.Run(tc.name, func(t *testing.T) {
			c := config()
			mechanic(&c, 81)
			c.Encounters.Encounters[0].Mechanics[0].ReactionMs = ptr(2000)
			removed := modeltest.At(tc.removed).Src(boss).Dst(victim).Spell(81, "Synthetic pool").Aura(model.AuraRemoved, "DEBUFF").Build()
			f := fight(sample(7000, 800, 1000), hit(7900, boss, victim, 81, 10), hit(8900, boss, victim, 81, 10), sample(9000, 500, 1000), removed, hit(9900, boss, victim, 81, 500), died(10000, victim))
			if d := forChronologicalVictim(t, f, c); (d.Cause == model.CauseAvoidable) != tc.charged {
				t.Fatalf("cause=%q owners=%v, want charged %v", d.Cause, d.Owners, tc.charged)
			}
		})
	}
}
