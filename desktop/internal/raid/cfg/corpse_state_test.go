package cfg_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// #202 and #204 at the cfg readers: the wipe call and the carrier read the
// shared corpse state (Revivals, Corpses), never the raw RESURRECT line.

func csDied(at int64, who string) model.Event {
	return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: who}, DiedFlag: model.Some(0)}
}
func csRez(at int64, who string) model.Event {
	return model.Event{TimeMs: at, Kind: model.Resurrect, Dst: model.Actor{ID: who}}
}
func csSample(at int64, who string, hp int64) model.Event {
	return model.Event{TimeMs: at, InfoUnit: who, HP: model.Some(hp), HPMax: model.Some(10000)}
}

// #202: e dies at 500 and a RESURRECT at 1500 is contradicted (0 HP at 1600)
// and never accepted: he stays dead, so b and d dying at 2000 and 3000 make
// three of six (0.4) at 3000. Accepted (positive sample), he is alive again
// and the call waits for the third death at 4010.
func TestWipeCallReadsTheEffectiveRevival(t *testing.T) {
	t.Parallel()
	ids := []string{"a", "b", "c", "d", "e", "f"}
	var players []model.Actor
	roles := map[string]string{}
	for _, id := range ids {
		players = append(players, model.Actor{ID: "Player-1-" + id})
		roles["Player-1-"+id] = "dps"
	}
	p := func(id string) string { return "Player-1-" + id }
	for _, tc := range []struct {
		name string
		hp   int64
		want int64
	}{
		{"contradicted", 0, 3000},
		{"accepted_control", 5000, 4010},
	} {
		ev := []model.Event{csDied(500, p("e")), csRez(1500, p("e")), csSample(1600, p("e"), tc.hp), csDied(2000, p("b")), csDied(3000, p("d")), csDied(4010, p("a"))}
		f := model.Fight{Players: players, Roles: roles, Events: ev}
		if got := cfg.WipeCall(f, cfg.Death{WipeDeadShare: .4}); got != model.Some(tc.want) {
			t.Errorf("%s: wipe call %+v, want %d", tc.name, got, tc.want)
		}
	}
}

// #204: a dies at 500 and a RESURRECT at 800 is contradicted (0 HP at 900):
// the carrier aura applied to his corpse at 1000 makes no carrier, so his
// splash on b at 2000 is charged to nobody. Accepted, the same aura makes him
// the carrier (charged after the grace).
func TestCarrierAuraOnACorpseMakesNoCarrier(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		hp   int64
		want []hitWant
	}{
		{"contradicted", 0, []hitWant{{}}},
		{"accepted_control", 5000, []hitWant{{carrier: "a", grace: true, charged: true}}},
	} {
		ev := []model.Event{csDied(500, "a"), csRez(800, "a"), csSample(900, "a", tc.hp), markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "b")}
		got := carrierHitsOf(ev, carrierHitsMechanic(0, 0, nil))
		if len(got) != len(tc.want) || got[0] != tc.want[0] {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
