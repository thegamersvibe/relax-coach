package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Every death line is in exactly one count, and Published is what Review lists.
func TestAccountCountsEveryDeathOnce(t *testing.T) {
	marked := func(at int64, m model.Again) model.Event {
		e := died(at, victim)
		e.Again = m
		return e
	}
	kill := func(at int64) model.Event {
		e := hit(at, boss, victim, 81, 500)
		e.InfoUnit, e.HP, e.HPMax = victim.ID, model.Some(0), model.Some(1000)
		return e
	}
	for _, x := range []struct {
		name   string
		class  string
		end    int64
		events []model.Event
		want   death.Account
	}{
		{"one death", "MAGE", 100000, []model.Event{died(20000, victim)}, death.Account{Published: 1}},
		{"at the run's end", "MAGE", 20000, []model.Event{died(20000, victim)}, death.Account{Published: 1}},
		{"after the run's end", "MAGE", 19999, []model.Event{died(20000, victim)}, death.Account{AfterEnd: 1}},
		{"no sign of life", "MAGE", 100000, []model.Event{died(20000, victim), marked(30000, model.NoLife)}, death.Account{Published: 1, Unproven: 1}},
		{"signs a spirit shows too, mage", "MAGE", 100000, []model.Event{died(20000, victim), marked(30000, model.SpiritOnly|model.InSpirit)}, death.Account{Published: 2}},
		{"signs a spirit shows too, priest", "PRIEST", 100000, []model.Event{died(15000, victim), marked(35000, model.SpiritOnly)}, death.Account{Published: 1, Unproven: 1}},
		{"the line ends his spirit", "PRIEST", 100000, []model.Event{marked(20000, model.InSpirit)}, death.Account{SpiritEnds: 1}},
		{"not in the pull's roster", "MAGE", 100000, []model.Event{died(20000, model.Actor{ID: "Player-0-NOBODY", Name: "Nobody"})}, death.Account{}},
		{"his hit and its line", "PRIEST", 100000, []model.Event{kill(20000), died(34000, victim)}, death.Account{Published: 1}},
		{"his hit, no line", "PRIEST", 100000, []model.Event{kill(39000)}, death.Account{Published: 1}},
		{"his hit after the run's end, no line", "PRIEST", 38999, []model.Event{kill(39000)}, death.Account{AfterEnd: 1}},
	} {
		t.Run(x.name, func(t *testing.T) {
			f := fight(x.events...)
			f.Classes, f.EndMs = map[string]string{victim.ID: x.class}, 40000
			var a death.Account
			a.Add(f, x.end)
			if a != x.want {
				t.Errorf("account %+v, want %+v", a, x.want)
			}
			if settled := x.want.AfterEnd+x.want.Unproven == 0; a.Settled(0) != settled || a.Settled(1) {
				t.Errorf("settled %v, with a lost death %v; want %v, false", a.Settled(0), a.Settled(1), settled)
			}
			if ds, _, _ := review(t, f, x.end, config()); len(ds) != a.Published+a.Unproven {
				t.Errorf("Review lists %d deaths, account %+v", len(ds), a)
			}
		})
	}
}
