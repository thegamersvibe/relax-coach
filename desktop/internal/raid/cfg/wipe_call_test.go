package cfg_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// WipeCall, shared by death (after-wipe deaths) and score (no avoidable
// charge after the call): the first death reaching the dead share (inclusive),
// every tank or every healer dead when toggled (never vacuously), with a
// resurrection reviving and a feign or a pet never counting.
func TestWipeCall(t *testing.T) {
	t.Parallel()
	p := func(n string) model.Actor { return model.Actor{ID: "Player-1-" + n} }
	a, b, tank, healer, d := p("a"), p("b"), p("tank"), p("healer"), p("d")
	pet := model.Actor{ID: "Pet-0-1-1-1-1-1"}
	died := func(at int64, who model.Actor) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: who, DiedFlag: model.Some(0)}
	}
	feign := func(at int64, who model.Actor) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: who, DiedFlag: model.Some(1)}
	}
	fight := func(ev ...model.Event) model.Fight {
		return model.Fight{Players: []model.Actor{a, b, tank, healer, d, pet}, Roles: map[string]string{tank.ID: "tank", healer.ID: "healer", a.ID: "dps", b.ID: "dps", d.ID: "dps"}, Events: ev}
	}
	share := func(s float64) cfg.Death { return cfg.Death{WipeDeadShare: s} }
	for _, tc := range []struct {
		name string
		f    model.Fight
		p    cfg.Death
		want model.Opt
	}{
		{"share_inclusive", fight(died(1000, a), died(2000, b)), share(.4), model.Some(2000)},
		{"share_not_reached", fight(died(1000, a), died(2000, b)), share(.41), model.Opt{}},
		{"pet_and_feign_not_players", fight(died(1000, a), died(1500, pet), feign(1600, b), died(2000, tank)), share(.4), model.Some(2000)},
		{"resurrection_revives", fight(died(1000, a), model.Event{TimeMs: 1500, Kind: model.Resurrect, Dst: a}, died(2000, b), died(3000, d)), share(.4), model.Some(3000)},
		{"all_tanks", fight(died(1000, tank)), cfg.Death{WipeAllTanksDead: true}, model.Some(1000)},
		{"tanks_off", fight(died(1000, tank)), cfg.Death{}, model.Opt{}},
		{"all_healers", fight(died(1000, healer)), cfg.Death{WipeAllHealersDead: true}, model.Some(1000)},
		{"healers_off", fight(died(1000, healer)), cfg.Death{WipeAllTanksDead: true}, model.Opt{}},
		{"no_vacuous_role", model.Fight{Players: []model.Actor{a, b}, Roles: map[string]string{a.ID: "dps", b.ID: "dps"}, Events: []model.Event{died(1000, a)}}, cfg.Death{WipeAllTanksDead: true, WipeAllHealersDead: true}, model.Opt{}},
	} {
		if got := cfg.WipeCall(tc.f, tc.p); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
