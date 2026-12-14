package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A player is a corpse from his death until he comes alive by cfg.Revivals,
// not until the raw RESURRECT line: when his next health sample after that
// line reads 0, the resurrection is contradicted and he stays a corpse until
// his first positive sample. A hit in between is neither admitted nor
// warning history, and a carrier pulse on him then is nobody's charge.
func TestCorpseEndsAtTheRevivalNotTheResurrectLine(t *testing.T) {
	t.Parallel()
	ms := func(v int64) *int64 { return &v }
	plain := cfg.Mechanic{ID: "pool", Spell: cfg.Spell{ID: 900}, Avoidable: true}
	reaction := plain
	reaction.ReactionMs = ms(2000)
	died := func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: who}, DiedFlag: model.Some(0)}
	}
	rez := func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.Resurrect, Src: model.Actor{ID: "c"}, Dst: model.Actor{ID: who}}
	}
	hp := func(at int64, who string, v int64) model.Event {
		return model.Event{TimeMs: at, InfoUnit: who, HP: model.Some(v), HPMax: model.Some(10000)}
	}
	for _, tc := range []struct {
		name   string
		m      cfg.Mechanic
		events []model.Event
		want   []int
	}{
		// died, rez (contradicted by the 0 sample), corpse tick, accepted at 4800, live tick
		{"contradicted_corpse_tick_no_warning", reaction, []model.Event{died(2000, "a"), rez(4100, "a"), hp(4200, "a", 0), hitEvent(4500, 900, "a"), hp(4800, "a", 8000), hitEvent(5300, 900, "a")}, nil},
		{"contradicted_corpse_tick_not_charged", plain, []model.Event{died(2000, "a"), rez(4100, "a"), hp(4200, "a", 0), hitEvent(4500, 900, "a"), hp(4800, "a", 8000), hitEvent(5300, 900, "a")}, []int{5}},
		// Controls: a confirmed resurrection revives at its line, and a
		// contradicted one never accepted keeps the corpse up to its line.
		{"confirmed_rez_live_tick_warns", reaction, []model.Event{died(2000, "a"), rez(4100, "a"), hp(4200, "a", 8000), hitEvent(4500, 900, "a"), hitEvent(5300, 900, "a")}, []int{4}},
		{"contradicted_never_accepted", plain, []model.Event{died(2000, "a"), hitEvent(3000, 900, "a"), rez(4100, "a"), hp(4200, "a", 0)}, nil},
		{"contradicted_then_died_again", plain, []model.Event{died(2000, "a"), hitEvent(3000, 900, "a"), rez(4100, "a"), hp(4200, "a", 0), died(5000, "a")}, nil},
	} {
		got := []int(nil)
		hits := cfg.AvoidableHits(tc.events, tc.m, nil)
		for i := range tc.events {
			if hits[i] {
				got = append(got, i)
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	// Carrier: b dies, a RESURRECT names him, his next sample reads 0; a's
	// pulse on him then lands on a corpse.
	m := carrierHitsMechanic(3000, 0, nil)
	for _, tc := range []struct {
		name   string
		events []model.Event
		want   []hitWant
	}{
		{"contradicted", []model.Event{markEvent(1000, "a", model.AuraApplied), died(2000, "b"), rez(3000, "b"), hp(3100, "b", 0), splashEvent(6000, "a", "b")}, []hitWant{{}}},
		{"accepted_later", []model.Event{markEvent(1000, "a", model.AuraApplied), died(2000, "b"), rez(3000, "b"), hp(3100, "b", 0), hp(5000, "b", 9000), splashEvent(6000, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
		{"confirmed", []model.Event{markEvent(1000, "a", model.AuraApplied), died(2000, "b"), rez(3000, "b"), hp(3100, "b", 9000), splashEvent(6000, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
	} {
		if got := carrierHitsOf(tc.events, m); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("carrier %s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
