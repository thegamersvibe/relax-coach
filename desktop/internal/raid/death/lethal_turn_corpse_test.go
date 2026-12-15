package death

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// lethalTurn (r2 F1): the boss swings the victim at 7000, the dead tank's
// corpse at 8500 (the tank died at 7500, revived at 8700) and the victim
// again at 9000. A swing on a corpse is no "back to a tank", so the turn
// that killed him is the 7000 one. Control: the same swing on the living
// tank makes 9000 the turn.
func TestLethalTurnIgnoresCorpseSwing(t *testing.T) {
	victim := modeltest.Player("Synthetic-victim-PvP-EU")
	tank := modeltest.Player("Synthetic-tank-PvP-EU")
	boss := modeltest.Creature("Synthetic boss", 71)
	swing := func(at int64, dst model.Actor) model.Event {
		return modeltest.At(at).Src(boss).Dst(dst).Damage(1, -1).Landed().Build()
	}
	for _, tc := range []struct {
		name string
		ev   []model.Event
		want int64
	}{
		{"corpse", []model.Event{swing(7000, victim), modeltest.At(7500).Dst(tank).Died(0).Build(), swing(8500, tank), {TimeMs: 8700, Kind: model.Resurrect, Dst: tank}, swing(9000, victim), modeltest.At(10000).Dst(victim).Died(0).Build()}, 7000},
		{"live_control", []model.Event{swing(7000, victim), swing(8500, tank), swing(9000, victim), modeltest.At(10000).Dst(victim).Died(0).Build()}, 9000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := model.Fight{Players: []model.Actor{victim, tank}, BossUnits: []string{boss.ID}, Roles: map[string]string{victim.ID: "dps", tank.ID: "tank"}, Events: tc.ev}
			v := newView(f)
			end := len(tc.ev) - 1
			c := context{view: v, victim: victim, at: 10000, end: end, params: cfg.Death{WindowMs: 10000}}
			c.start, c.window = v.deathWindow(victim.ID, 0, c.end)
			if got := v.events[lethalTurn(&c, boss.ID)].TimeMs; got != tc.want {
				t.Fatalf("lethal turn at %d, want %d", got, tc.want)
			}
		})
	}
}
