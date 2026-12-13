package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Follow-ups to the per-hit admission: hits on a corpse are no warning
// history; locks are held per aura id (overlapping, snapshotted or refreshed
// locks: removing one keeps the others); a repeat at exactly min_reaction_ms
// is a new hit, not the same warning.
func TestAvoidableHitsFollowups(t *testing.T) {
	t.Parallel()
	ms := func(v int64) *int64 { return &v }
	plain := cfg.Mechanic{ID: "pool", Spell: cfg.Spell{ID: 900}, Avoidable: true}
	reaction := plain
	reaction.ReactionMs = ms(2000)
	minReaction := reaction
	minReaction.MinReactionMs = ms(500)
	two := plain
	two.LockAuras, two.LockAfterMs = []int64{777, 778}, ms(1000)
	died := func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: who}, DiedFlag: model.Some(0)}
	}
	rez := func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.Resurrect, Src: model.Actor{ID: "c"}, Dst: model.Actor{ID: who}}
	}
	both := []model.Combatant{{PlayerID: "a", Auras: []model.Aura{{SpellID: 777}, {SpellID: 778}}}}
	for _, tc := range []struct {
		name   string
		m      cfg.Mechanic
		snap   []model.Combatant
		events []model.Event
		want   []int
	}{
		{"corpse_tick_no_warning", reaction, nil, []model.Event{died(2000, "a"), hitEvent(4000, 900, "a"), rez(4100, "a"), hitEvent(4900, 900, "a"), hitEvent(5500, 900, "a")}, []int{4}},
		{"corpse_ticks_not_charged", plain, nil, []model.Event{died(2000, "a"), hitEvent(4000, 900, "a"), rez(4100, "a"), hitEvent(4900, 900, "a")}, []int{3}},
		{"two_locks_applied_one_removed", two, nil, []model.Event{auraEvent(500, 777, "a", model.AuraApplied), auraEvent(600, 778, "a", model.AuraApplied), auraEvent(1000, 777, "a", model.AuraRemoved), hitEvent(2500, 900, "a")}, nil},
		{"two_locks_snapshot_one_removed", two, both, []model.Event{auraEvent(1000, 777, "a", model.AuraRemoved), hitEvent(2500, 900, "a")}, nil},
		{"lock_refresh_other_aura_one_removed", two, nil, []model.Event{auraEvent(500, 777, "a", model.AuraApplied), auraEvent(600, 778, "a", model.AuraRefresh), auraEvent(1000, 777, "a", model.AuraRemoved), hitEvent(2500, 900, "a")}, nil},
		{"two_locks_both_removed", two, both, []model.Event{auraEvent(1000, 777, "a", model.AuraRemoved), auraEvent(1100, 778, "a", model.AuraRemoved), hitEvent(2101, 900, "a")}, []int{2}},
		{"repeat_at_min_reaction_ms", minReaction, nil, []model.Event{hitEvent(1000, 900, "a"), hitEvent(1500, 900, "a")}, []int{1}},
	} {
		got := []int(nil)
		hits := cfg.AvoidableHits(tc.events, tc.m, tc.snap)
		for i := range tc.events {
			if hits[i] {
				got = append(got, i)
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Carrier hits: a splash on a pet (not a fight player) is no carrier hit at
// all; two overlapping locks on the carrier keep him locked until both end.
func TestCarrierHitsFollowups(t *testing.T) {
	t.Parallel()
	pet := carrierHitsOf([]model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(5000, "a", "pet")}, carrierHitsMechanic(3000, 0, nil))
	if len(pet) != 0 {
		t.Errorf("splash on a pet: got %v, want no hit", pet)
	}
	m := carrierHitsMechanic(3000, 0, nil)
	m.LockAuras, m.LockAfterMs = []int64{777, 778}, func(v int64) *int64 { return &v }(1000)
	got := carrierHitsOf([]model.Event{markEvent(1000, "a", model.AuraApplied), auraEvent(4000, 777, "a", model.AuraApplied), auraEvent(4100, 778, "a", model.AuraApplied), auraEvent(4500, 777, "a", model.AuraRemoved), splashEvent(6000, "a", "b")}, m)
	if want := []hitWant{{}}; !reflect.DeepEqual(got, want) {
		t.Errorf("overlapping locks: got %v, want %v", got, want)
	}
}
