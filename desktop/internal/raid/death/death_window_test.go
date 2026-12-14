package death

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// deathWindow keeps the victim's lines at the death millisecond (logged
// before the death line): the recap evidence reads them. A line of another
// player is not his.
func TestDeathWindowKeepsTheDeathMillisecond(t *testing.T) {
	victim := modeltest.Player("Synthetic-victim-PvP-EU")
	healer := modeltest.Player("Synthetic-healer-PvP-EU")
	ev := []model.Event{
		modeltest.At(9000).Src(healer).Dst(victim).Heal(100, 0).Build(),
		modeltest.At(10000).Src(healer).Dst(victim).Heal(100, 0).Build(),
		modeltest.At(10000).Src(healer).Dst(healer).Heal(100, 0).Build(),
		modeltest.At(10000).Dst(victim).Died(0).Build(),
	}
	v := newView(model.Fight{Players: []model.Actor{victim, healer}, Events: ev})
	start, window := v.deathWindow(victim.ID, 0, len(ev)-1)
	if start != 0 || len(window) != 3 || window[1].TimeMs != 10000 || window[2].Kind != model.UnitDied {
		t.Fatalf("start=%d window=%d lines, want 0 and the heals at 9000 and 10000 plus the death line", start, len(window))
	}
}
