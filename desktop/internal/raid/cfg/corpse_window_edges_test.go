package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func corpseEdgeEvents() (died, rez func(int64, string) model.Event, hp func(int64, string, int64) model.Event) {
	died = func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: who}, DiedFlag: model.Some(0)}
	}
	rez = func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.Resurrect, Src: model.Actor{ID: "c"}, Dst: model.Actor{ID: who}}
	}
	hp = func(at int64, who string, v int64) model.Event {
		return model.Event{TimeMs: at, InfoUnit: who, HP: model.Some(v), HPMax: model.Some(10000)}
	}
	return
}

func admitted(events []model.Event, m cfg.Mechanic) []int {
	var got []int
	hits := cfg.AvoidableHits(events, m, nil)
	for i := range events {
		if hits[i] {
			got = append(got, i)
		}
	}
	return got
}

// The corpse window's edges. A corpse covers the lines strictly after the
// death and strictly before the line that revives the player; a revival
// clears the player's resurrection line; a RESURRECT on a living player
// is no resurrection line at all.
func TestCorpseWindowEdges(t *testing.T) {
	t.Parallel()
	died, rez, hp := corpseEdgeEvents()
	plain := cfg.Mechanic{ID: "pool", Spell: cfg.Spell{ID: 900}, Avoidable: true}
	liveHitWithInfo := hitEvent(4500, 900, "a")
	liveHitWithInfo.InfoUnit, liveHitWithInfo.HP, liveHitWithInfo.HPMax = "a", model.Some(8000), model.Some(10000)
	for _, tc := range []struct {
		name   string
		events []model.Event
		want   []int
	}{
		// A live hit before the first death; the contradicted resurrection is
		// accepted at 5000. The revival ends the corpse: neither the hit
		// before the death nor the one after the revival is a corpse hit.
		{"revival_clears_the_resurrection_line", []model.Event{hp(500, "a", 8000), hitEvent(1000, 900, "a"), died(2000, "a"), rez(3000, "a"), hp(3100, "a", 0), hp(5000, "a", 8000), hitEvent(5500, 900, "a")}, []int{1, 6}},
		// The accepting sample is the damage line itself (victim info at
		// 8000 HP): he is alive on that line, so the hit counts.
		{"accepting_line_is_alive", []model.Event{died(2000, "a"), rez(3000, "a"), hp(3100, "a", 0), liveHitWithInfo}, []int{3}},
		// A RESURRECT naming a living player, then his death: the hits before
		// the death are live hits.
		{"resurrect_on_a_living_player", []model.Event{hp(500, "a", 8000), hitEvent(1000, 900, "a"), rez(1500, "a"), hitEvent(1700, 900, "a"), died(2000, "a")}, []int{1, 3}},
		// A death with no later resurrection line: the log may omit a
		// self-resurrection, so the hit keeps the plain reading.
		{"no_resurrection_line_keeps_the_hit", []model.Event{died(2000, "a"), hitEvent(3000, 900, "a")}, []int{1}},
	} {
		if got := admitted(tc.events, plain); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Ruling (hermes, 13 Dec): a resurrection the log contradicts (his next
// sample reads 0) and never accepts does not revive him. The corpse runs to
// his next death or the fight end, so a tick after it is not admitted; the
// carrier reads the same corpse state.
func TestCorpseAfterANeverAcceptedResurrectionRunsToTheFightEnd(t *testing.T) {
	died, rez, hp := corpseEdgeEvents()
	plain := cfg.Mechanic{ID: "pool", Spell: cfg.Spell{ID: 900}, Avoidable: true}
	events := []model.Event{died(2000, "a"), rez(3000, "a"), hp(3100, "a", 0), hitEvent(4500, 900, "a")}
	if got := admitted(events, plain); got != nil {
		t.Errorf("tick after a never-accepted resurrection: got %v, want none", got)
	}
	// He dies again: the corpse ran to that death, and the hit after the
	// second death (no resurrection line follows it) keeps the plain reading.
	again := []model.Event{died(2000, "a"), rez(3000, "a"), hp(3100, "a", 0), hitEvent(4500, 900, "a"), died(5000, "a"), hitEvent(5500, 900, "a")}
	if got := admitted(again, plain); !reflect.DeepEqual(got, []int{5}) {
		t.Errorf("never-accepted resurrection, then died again: got %v, want [5]", got)
	}
}
