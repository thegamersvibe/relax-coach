package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.12.0, fix 2: a healing priest's UNIT_DIED comes when Spirit of
// Redemption ends, 15 s after the hit that took him to 0 health. The helper
// maps that line to the hit, to -1 when the hit had its own death line, and
// leaves every other death alone. The killing hit is at 10000 throughout.
func TestSpiritDeaths(t *testing.T) {
	t.Parallel()
	hit := func(at, hp int64) model.Event {
		e := hitEvent(at, 900, "a")
		e.InfoUnit, e.HP, e.HPMax = "a", model.Some(hp), model.Some(1000)
		return e
	}
	died := func(at int64) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	}
	res := func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.Resurrect, Dst: model.Actor{ID: who}}
	}
	other := hit(10000, 0)
	other.InfoUnit = "b" // the health shown is not his
	source := hit(10000, 0)
	source.Stream = model.SwingSource
	feign := died(25000)
	feign.DiedFlag = model.Some(1)
	const priest = "PRIEST"
	for _, tc := range []struct {
		name, class, spec string
		events            []model.Event
		want              map[int]int
	}{
		{"spirit", priest, "", []model.Event{hit(9000, 400), hit(10000, 0), died(25000)}, map[int]int{2: 1}},
		{"spec_only", "", "PRIEST.holy", []model.Event{hit(10000, 0), died(25000)}, map[int]int{1: 0}},
		{"14499ms", priest, "", []model.Event{hit(10000, 0), died(24499)}, nil},
		{"14500ms", priest, "", []model.Event{hit(10000, 0), died(24500)}, map[int]int{1: 0}},
		{"15500ms", priest, "", []model.Event{hit(10000, 0), died(25500)}, map[int]int{1: 0}},
		{"15501ms", priest, "", []model.Event{hit(10000, 0), died(25501)}, nil},
		{"normal_death", priest, "", []model.Event{hit(10000, 0), died(10001)}, nil},
		{"other_class", "WARRIOR", "WARRIOR.fury", []model.Event{hit(10000, 0), died(25000)}, nil},
		{"class_unknown", "", "", []model.Event{hit(10000, 0), died(25000)}, nil},
		{"resurrected_between", priest, "", []model.Event{hit(10000, 0), res(12000, "a"), died(25000)}, nil},
		{"someone_else_resurrected", priest, "", []model.Event{hit(10000, 0), res(12000, "b"), died(25000)}, map[int]int{2: 0}},
		{"logged_twice", priest, "", []model.Event{hit(10000, 0), died(10001), died(25000)}, map[int]int{2: -1}},
		// He was up again with no resurrection line and died a second time.
		{"killed_again", priest, "", []model.Event{hit(10000, 0), hit(24900, 0), died(25000)}, nil},
		{"died_again", priest, "", []model.Event{hit(10000, 0), died(20000), died(25000)}, nil},
		// A spirit shows positive health and can be hit; that is no new life.
		{"spirit_is_hit", priest, "", []model.Event{hit(10000, 0), hit(15000, 700), died(25000)}, map[int]int{2: 0}},
		{"never_at_zero", priest, "", []model.Event{hit(10000, 1), died(25000)}, nil},
		{"not_his_health", priest, "", []model.Event{other, died(25000)}, nil},
		{"swing_source_copy", priest, "", []model.Event{source, died(25000)}, nil},
		{"feign", priest, "", []model.Event{hit(10000, 0), feign}, nil},
		{"clock_steps_back", priest, "", []model.Event{hit(10000, 0), hit(10200, 500), hit(10100, 500), died(25000)}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := model.Fight{Events: tc.events, Classes: map[string]string{"a": tc.class}, Specs: map[string]string{"a": tc.spec}}
			if got := cfg.SpiritDeaths(f); len(got)+len(tc.want) > 0 && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
