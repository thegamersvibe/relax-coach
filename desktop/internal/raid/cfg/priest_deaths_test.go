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
