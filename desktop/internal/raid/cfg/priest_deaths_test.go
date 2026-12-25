package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.14.0: a priest dies at the killing hit however his spirit's death
// line comes. late maps such a line to the hit, open holds the hits that never
// got a line. The killing hit is at 10000 throughout.
func TestPriestDeaths(t *testing.T) {
	t.Parallel()
	hit := func(hp, most int64) model.Event {
		e := hitEvent(10000, 900, "a")
		e.InfoUnit, e.HP, e.HPMax = "a", model.Some(hp), model.Some(most)
		return e
	}
	line := func(at int64, kind model.Kind, who string) model.Event {
		return model.Event{TimeMs: at, Kind: kind, Dst: model.Actor{ID: who}, DiedFlag: model.Some(0)}
	}
	killed := hit(0, 1000)
	const died, res = model.UnitDied, model.Resurrect
	for _, tc := range []struct {
		name, class string
		events      []model.Event
		late        map[int]int
		open        map[int]bool
	}{
		{"spirit", "PRIEST", []model.Event{killed, line(25000, died, "a")}, map[int]int{1: 0}, nil},
		{"spirit_ends_early", "PRIEST", []model.Event{killed, line(18600, died, "a")}, map[int]int{1: 0}, nil},
		{"line_after_1000ms", "PRIEST", []model.Event{killed, line(11000, died, "a")}, map[int]int{1: 0}, nil},
		{"line_after_999ms", "PRIEST", []model.Event{killed, line(10999, died, "a")}, nil, nil},
		{"logged_twice", "PRIEST", []model.Event{killed, line(10001, died, "a"), line(25000, died, "a")}, map[int]int{2: -1}, nil},
		{"revived_first", "PRIEST", []model.Event{killed, line(12000, res, "a"), line(40000, res, "b")}, nil, map[int]bool{0: true}},
		{"pull_ended_first", "PRIEST", []model.Event{killed, line(25500, res, "b")}, nil, map[int]bool{0: true}},
		{"no_line_in_time", "PRIEST", []model.Event{killed, line(25501, res, "b")}, nil, nil},
		{"0_of_0_health", "PRIEST", []model.Event{hit(0, 0), line(12000, res, "b")}, nil, nil},
		{"other_class", "WARRIOR", []model.Event{killed, line(18600, died, "a")}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			late, open := cfg.PriestDeaths(model.Fight{Events: tc.events, Classes: map[string]string{"a": tc.class}})
			if len(late)+len(tc.late) > 0 && !reflect.DeepEqual(late, tc.late) || len(open)+len(tc.open) > 0 && !reflect.DeepEqual(open, tc.open) {
				t.Fatalf("got %v %v, want %v %v", late, open, tc.late, tc.open)
			}
		})
	}
}

// A hit at 0 health on a priest who is already dead opens no second death,
// with or without a resurrection later. The log may omit a resurrection: then
// health above 0 is a new life once it can no longer be the spirit's.
func TestCorpseHitIsNoSecondDeath(t *testing.T) {
	t.Parallel()
	hit := func(at, hp int64) model.Event {
		e := hitEvent(at, 900, "a")
		e.InfoUnit, e.HP, e.HPMax = "a", model.Some(hp), model.Some(1000)
		return e
	}
	line := func(at int64, kind model.Kind) model.Event {
		return model.Event{TimeMs: at, Kind: kind, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	}
	first := []model.Event{hit(10000, 0), line(10001, model.UnitDied)}
	for _, tc := range []struct {
		name string
		more []model.Event
		open map[int]bool
	}{
		{"revived_later", []model.Event{hit(11000, 0), line(13000, model.Resurrect), hit(13100, 500)}, nil},
		{"spirit_health_then_revived", []model.Event{hit(10500, 1000), hit(11000, 0), line(13000, model.Resurrect), hit(13100, 500)}, nil},
		{"never_revived", []model.Event{hit(11000, 0)}, nil},
		{"revived_and_killed", []model.Event{line(13000, model.Resurrect), hit(13100, 500), hit(20000, 0)}, map[int]bool{4: true}},
		{"health_in_the_spirit's_time", []model.Event{hit(25501, 500), hit(27000, 0)}, nil},
		{"alive_without_one,_killed,_then_revived", []model.Event{hit(25502, 500), hit(27000, 0), line(30000, model.Resurrect)}, map[int]bool{3: true}},
		{"alive_without_a_resurrection_line", []model.Event{hit(25502, 500), hit(27000, 0)}, map[int]bool{3: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			late, open := cfg.PriestDeaths(model.Fight{Events: append(first[:2:2], tc.more...), Classes: map[string]string{"a": "PRIEST"}})
			if len(late) != 0 || len(open)+len(tc.open) > 0 && !reflect.DeepEqual(open, tc.open) {
				t.Fatalf("got %v %v, want only %v", late, open, tc.open)
			}
		})
	}
}

// The spirit's 15.5 s run to the end of the pull, whatever line is the last
// one stored. Without a known length the last line is the end.
func TestSpiritLimitEndsWithThePull(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		hit, last int64
		length    model.Opt
		trashEnd  int64
		open      bool
	}{
		{"line after the pull", 145000, 160900, model.Some(60000), 0, true},
		{"15500 ms before the end", 144500, 160900, model.Some(60000), 0, true},
		{"15501 ms before the end", 144499, 150000, model.Some(60000), 0, false},
		{"length unknown, in time", 145000, 160500, model.Opt{}, 0, true},
		{"length unknown, too late", 145000, 160501, model.Opt{}, 0, false},
		{"trash, in time", 145000, 150000, model.Opt{}, 160500, true},
		{"trash, too late", 145000, 150000, model.Opt{}, 160501, false},
	} {
		kill := hitEvent(tc.hit, 900, "a")
		kill.InfoUnit, kill.HP, kill.HPMax = "a", model.Some(0), model.Some(1000)
		for _, on := range []string{"a", "b"} { // whose the last line is does not matter
			f := model.Fight{StartMs: 100000, DurationMs: tc.length, EndMs: tc.trashEnd, Boss: tc.trashEnd == 0, Events: []model.Event{kill, hitEvent(tc.last, 900, on)}, Classes: map[string]string{"a": "PRIEST"}}
			if late, open := cfg.PriestDeaths(f); len(late) != 0 || open[0] != tc.open || len(open) > 1 {
				t.Errorf("%s, last line on %s: %v %v, want a death: %v", tc.name, on, late, open, tc.open)
			}
		}
	}
	if late, open := cfg.PriestDeaths(model.Fight{StartMs: 100000, DurationMs: model.Some(60000), Boss: true}); len(late)+len(open) != 0 {
		t.Errorf("no events: %v %v", late, open)
	}
}

// The health of a spirit is told from the priest's own, also when his only
// death line came at once.
func TestSpiritHealth(t *testing.T) {
	t.Parallel()
	hit := func(at, hp int64) model.Event {
		e := hitEvent(at, 900, "a")
		e.InfoUnit, e.HP, e.HPMax = "a", model.Some(hp), model.Some(1000)
		return e
	}
	line := func(at int64, kind model.Kind) model.Event {
		return model.Event{TimeMs: at, Kind: kind, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	}
	for _, tc := range []struct {
		name, class string
		events      []model.Event
		want        map[int]bool
	}{
		{"line at once", "PRIEST", []model.Event{hit(10000, 0), line(10001, model.UnitDied), hit(25501, 1000), hit(25502, 1000)}, map[int]bool{2: true}},
		{"late line", "PRIEST", []model.Event{hit(9000, 500), hit(10000, 0), hit(11000, 1000), line(13000, model.UnitDied), hit(14000, 1000)}, map[int]bool{2: true}},
		{"no line", "PRIEST", []model.Event{hit(10000, 0), hit(11000, 1000)}, map[int]bool{1: true}},
		{"revived", "PRIEST", []model.Event{hit(10000, 0), hit(11000, 1000), line(12000, model.Resurrect), hit(12001, 500)}, map[int]bool{1: true}},
		{"another class", "DRUID", []model.Event{hit(10000, 0), line(10001, model.UnitDied), hit(11000, 1000)}, map[int]bool{}},
		{"clock steps back", "PRIEST", []model.Event{hit(10000, 0), line(10001, model.UnitDied), hit(9999, 1000)}, map[int]bool{}},
	} {
		if got := cfg.SpiritHealth(model.Fight{Events: tc.events, Classes: map[string]string{"a": tc.class}}, "a"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The line that ends a spirit leaves none behind: health above 0 after it is a
// new life at once, also without a resurrection line. A further hit at 0 health
// alone is not.
func TestHealthAfterTheSpiritIsANewLife(t *testing.T) {
	t.Parallel()
	hit := func(at, hp int64) model.Event {
		e := hitEvent(at, 900, "a")
		e.InfoUnit, e.HP, e.HPMax = "a", model.Some(hp), model.Some(1000)
		return e
	}
	died := func(at int64) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	}
	first := []model.Event{hit(120000, 0), hit(121000, 1000), died(135000)}
	for _, tc := range []struct {
		name string
		more []model.Event
		late map[int]int
		open map[int]bool
	}{
		{"killed again, pull ends", []model.Event{hit(138000, 300), hit(149000, 200), hit(150000, 0)}, map[int]int{2: 0}, map[int]bool{5: true}},
		{"killed again, second line", []model.Event{hit(138000, 300), hit(149000, 200), hit(150000, 0), died(155000)}, map[int]int{2: 0, 6: 5}, map[int]bool{}},
		{"only a hit when dead", []model.Event{hit(150000, 0)}, map[int]int{2: 0}, map[int]bool{}},
	} {
		f := model.Fight{StartMs: 100000, DurationMs: model.Some(60000), Boss: true, Events: append(first[:3:3], tc.more...), Classes: map[string]string{"a": "PRIEST"}}
		if late, open := cfg.PriestDeaths(f); !reflect.DeepEqual(late, tc.late) || !reflect.DeepEqual(open, tc.open) {
			t.Errorf("%s: %v %v, want %v %v", tc.name, late, open, tc.late, tc.open)
		}
	}
}
