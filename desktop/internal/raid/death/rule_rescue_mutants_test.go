package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// D14: surviving rescue mutants (review S5; second opinion survivors 6, 7).

// Review S5: heals on a player above half health are not triage, however
// often: the healer stays an owner.
func TestRescueTopUpsAreNotTriage(t *testing.T) {
	var tops []model.Event
	for _, ms := range []int64{4500, 6500, 8500} {
		tops = append(tops, unitSample(ms-100, other, 900, 1000), modeltest.At(ms).Src(healer2).Dst(other).Heal(50, 0).Build())
	}
	wantDeath(t, forVictim(t, bleed(tops...), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
}

// Survivor 6: a healer exactly 40 yards away is in range.
func TestRescueRangeBoundaryInclusive(t *testing.T) {
	f := bleed()
	for i, e := range f.Events {
		if e.InfoUnit == healer2.ID && e.X.Present {
			f.Events[i].X = model.Some(4000)
		}
	}
	wantDeath(t, forVictim(t, f, rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
}

// Survivor 7: a position logged exactly rescue_position_ms before the death
// is fresh.
func TestRescuePositionFreshnessInclusive(t *testing.T) {
	f := bleed()
	for i, e := range f.Events {
		if e.X.Present {
			f.Events[i].TimeMs = 6500 // death at 9500, rescue_position_ms 3000
		}
	}
	f = chronological(f)
	wantDeath(t, forVictim(t, f, rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
}
