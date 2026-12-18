package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestA05RescueHalfHealth(t *testing.T) {
	for _, hp := range []int64{499, 500, 501} {
		var events []model.Event
		for _, ms := range []int64{4500, 6500, 8500} {
			events = append(events, unitSample(ms-100, other, hp, 1000), modeltest.At(ms).Src(healer2).Dst(other).Heal(100, 0).Build())
		}
		owners := []string{healer.Name}
		if hp > 500 {
			owners = append(owners, healer2.Name)
		}
		wantDeath(t, forVictim(t, bleed(events...), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", owners...)
	}
}
