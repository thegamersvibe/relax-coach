package score

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// TankMarkers splits specs.json tank_markers for the fights package (1.9.11
// R2). Stance markers are tracked from COMBATANT_INFO and aura events. Bear
// form markers come from the 1.9.12 druid form timeline, one helper for both
// uses, so a druid already in bear at the pull is marked from the pull start
// (its back-fill), not only after his first form event. bear is nil when no
// marker is a bear form aura.
func TankMarkers(c cfg.Config) (stance []int64, bear func(model.Fight, string) [][2]int64) {
	var bearIDs []int64
	if c.Specs.DruidForms != nil {
		bearIDs = c.Specs.DruidForms.Bear.Auras
	}
	marksBear := false
	for _, id := range c.Specs.TankMarkers {
		if slices.Contains(bearIDs, id) {
			marksBear = true
		} else {
			stance = append(stance, id)
		}
	}
	if marksBear {
		bear = func(f model.Fight, id string) [][2]int64 { return druidFormTimeline(f, id, c).bearSpans }
	}
	return stance, bear
}
