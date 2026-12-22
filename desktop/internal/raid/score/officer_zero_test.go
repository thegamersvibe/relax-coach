package score_test

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// An officer weight of 0 on one avoidable ability removes its charge but keeps
// it in the built-in eligibility (scoring 1.10.6 A08-05): the hit is not in
// avoidable_damage or the per-spell list, the officer note names it, and the
// Mechanics points equal the same pull without the hit. A hit of that ability
// with no amount leaves the part unmeasured, as the built-in policy does, so
// a weight of 0 is continuous with a small weight (mutant score #299).
func TestOfficerZeroWeightKeepsEligibility(t *testing.T) {
	zero := officerConfig(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`)
	hit := officerWaterFight()
	a := hit.Players[0]
	control := officerWaterFight()
	control.Events = control.Events[:len(control.Events)-1] // the same pull without the Boiling Water hit

	t.Run("hit with an amount", func(t *testing.T) {
		p := avoidableCounts(t, hit, zero, a)
		want := avoidableCounts(t, control, zero, a)
		if p.Evidence.Counts["avoidable_damage"] != 0 || p.Evidence.Counts["avoidable_spell_1328846_hits"] != 0 || p.Evidence.Counts["avoidable_spell_1328846_damage"] != 0 {
			t.Fatalf("a weight-0 hit was charged: %+v", p.Evidence.Counts)
		}
		if !strings.Contains(p.Evidence.Text, "Boiling Water: weight 0 set by officers") {
			t.Fatalf("missing officer note: %q", p.Evidence.Text)
		}
		if p.Tenths != want.Tenths || p.Evidence.Counts["points_tenths.avoidable"] != want.Evidence.Counts["points_tenths.avoidable"] || p.Evidence.Counts["measured.avoidable"] != 1 {
			t.Fatalf("points differ from the no-hit pull: %+v vs %+v", p, want)
		}
	})

	t.Run("hit without an amount", func(t *testing.T) {
		f := officerWaterFight()
		last := &f.Events[len(f.Events)-1]
		last.Amount, last.Overkill = model.Opt{}, model.Opt{}
		builtIn := avoidableCounts(t, f, officerConfig(t, ""), a)
		if builtIn.Evidence.Counts["measured.avoidable"] != 0 {
			t.Fatalf("fixture: the built-in policy must leave an amountless hit unmeasured: %+v", builtIn)
		}
		if p := avoidableCounts(t, f, zero, a); p.Evidence.Counts["measured.avoidable"] != 0 {
			t.Fatalf("officer weight 0 measured a pull the built-in policy cannot: %+v", p)
		}
	})
}
