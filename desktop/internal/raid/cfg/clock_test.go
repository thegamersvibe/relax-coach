package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// One backward step anywhere in log order breaks the clock; equal stamps
// do not.
func TestMonotonic(t *testing.T) {
	t.Parallel()
	at := func(ms ...int64) []model.Event {
		var out []model.Event
		for _, m := range ms {
			out = append(out, model.Event{TimeMs: m})
		}
		return out
	}
	for _, tc := range []struct {
		name string
		ev   []model.Event
		want bool
	}{
		{"empty", nil, true}, {"equal", at(1000, 1000, 1000), true}, {"rising", at(1000, 1001, 2000), true},
		{"step_first_pair", at(1000, 999, 2000), false}, {"step_last_pair", at(1000, 2000, 1999), false},
	} {
		if got := cfg.Monotonic(tc.ev); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A resurrection revives at its line unless the player's next health sample
// (before his next death or resurrection) reads 0; then at his first
// positive sample after it, or never. Other players' samples do not count.
func TestRevivals(t *testing.T) {
	t.Parallel()
	rez := func(who string) model.Event {
		return model.Event{Kind: model.Resurrect, Dst: model.Actor{ID: who}}
	}
	hp := func(who string, v int64) model.Event {
		return model.Event{InfoUnit: who, HP: model.Some(v), HPMax: model.Some(100)}
	}
	noHP := model.Event{InfoUnit: "a"}
	died := model.Event{Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	for _, tc := range []struct {
		name string
		ev   []model.Event
		want map[int][]string
	}{
		{"no_sample", []model.Event{rez("a")}, map[int][]string{0: {"a"}}},
		{"confirmed", []model.Event{rez("a"), hp("a", 50)}, map[int][]string{0: {"a"}}},
		{"contradicted", []model.Event{rez("a"), hp("a", 0)}, map[int][]string{}},
		{"accepted_later", []model.Event{rez("a"), hp("a", 0), noHP, hp("a", 0), hp("a", 40)}, map[int][]string{4: {"a"}}},
		{"other_player_sample", []model.Event{rez("a"), hp("b", 0)}, map[int][]string{0: {"a"}}},
		{"death_ends_search", []model.Event{rez("a"), hp("a", 0), died, hp("a", 40)}, map[int][]string{}},
		{"next_rez_ends_search", []model.Event{rez("a"), rez("a"), hp("a", 0)}, map[int][]string{0: {"a"}}},
		{"no_target", []model.Event{rez("")}, map[int][]string{}},
	} {
		if got := cfg.Revivals(tc.ev); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
