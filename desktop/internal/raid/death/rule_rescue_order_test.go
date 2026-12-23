package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// D11 (second opinion #11): triage reads the patient's health before the
// heal, not the heal's own post-event sample (the ordering the low_health
// path documents). Heals on a player at 30% that lift him to 70% on that
// event, spaced under gcd + reaction, keep the healer busy.
func TestRescueTriageReadsHealthBeforeTheHeal(t *testing.T) {
	var triage []model.Event
	for _, ms := range []int64{4500, 6500, 8500} {
		h := modeltest.At(ms).Src(healer2).Dst(other).Heal(400, 0).Build()
		h.InfoUnit, h.HP, h.HPMax = other.ID, model.Some(700), model.Some(1000)
		triage = append(triage, unitSample(ms-100, other, 300, 1000), h)
	}
	wantDeath(t, forVictim(t, bleed(triage...), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
}
