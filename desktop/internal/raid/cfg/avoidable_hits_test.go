package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func hitEvent(at int64, spell int64, dst string) model.Event {
	return model.Event{TimeMs: at, Kind: model.Damage, SpellID: spell, Src: model.Actor{ID: "boss"}, Dst: model.Actor{ID: dst}, Amount: model.Some(100)}
}

func auraEvent(at int64, aura int64, who string, k model.Kind) model.Event {
	return model.Event{TimeMs: at, Kind: k, SpellID: aura, Src: model.Actor{ID: "boss"}, Dst: model.Actor{ID: who}}
}

// E7 per-hit admission: with no filter every landed, sourced, non-melee hit
// of the spell counts; reaction_ms charges only staying (a hit at most
// reaction_ms after the same player's previous hit of the spell);
// exempt_aura/exempt_after_ms frees hits while the aura is held and just
// after it is removed (the dip that washes it off).
func TestAvoidableHits(t *testing.T) {
	t.Parallel()
	plain := cfg.Mechanic{ID: "pool", Spell: cfg.Spell{ID: 900}, Avoidable: true}
	reaction := plain
	reaction.ReactionMs = func(v int64) *int64 { return &v }(2000)
	exempt := plain
	exempt.ExemptAura, exempt.ExemptAfterMs = 701, func(v int64) *int64 { return &v }(1500)
	halfExempt := plain
	halfExempt.ExemptAura = 900 // no exempt_after_ms: the aura id is not read at all
	notAvoidable := plain
	notAvoidable.Avoidable = false
	minReaction := reaction
	minReaction.MinReactionMs = func(v int64) *int64 { return &v }(500)
	locked := reaction
	locked.LockAuras, locked.LockAfterMs = []int64{777}, func(v int64) *int64 { return &v }(1000)
	lockedPlain := plain
	lockedPlain.LockAuras, lockedPlain.LockAfterMs = []int64{777}, func(v int64) *int64 { return &v }(1000)
	death := func(at int64, who string) model.Event {
		return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: who}, DiedFlag: model.Some(0)}
	}
	melee := hitEvent(1000, 900, "a")
	melee.Stream = model.SwingSource
	environment := hitEvent(1000, 900, "a")
	environment.Src = model.Actor{}
	for _, tc := range []struct {
		name   string
		m      cfg.Mechanic
		events []model.Event
		want   []int
	}{
		{"plain", plain, []model.Event{hitEvent(1000, 900, "a"), hitEvent(1000, 901, "a"), melee, environment, auraEvent(1000, 900, "a", model.AuraApplied), hitEvent(5000, 900, "b")}, []int{0, 5}},
		{"not_avoidable", notAvoidable, []model.Event{hitEvent(1000, 900, "a")}, nil},
		{"reaction", reaction, []model.Event{hitEvent(1000, 900, "a"), hitEvent(2000, 900, "a"), hitEvent(2500, 900, "b"), hitEvent(4000, 900, "a"), hitEvent(6001, 900, "a"), hitEvent(6500, 900, "b")}, []int{1, 3}},
		{"reaction_counts_uncounted_previous", reaction, []model.Event{hitEvent(1000, 900, "a"), hitEvent(3000, 900, "a"), hitEvent(5001, 900, "a")}, []int{1}},
		{"exempt", exempt, []model.Event{auraEvent(1000, 701, "a", model.AuraApplied), hitEvent(2000, 900, "a"), hitEvent(2000, 900, "b"), auraEvent(3000, 701, "a", model.AuraRemoved), hitEvent(4500, 900, "a"), hitEvent(4501, 900, "a")}, []int{2, 5}},
		{"exempt_needs_both_fields", halfExempt, []model.Event{hitEvent(1000, 900, "a"), auraEvent(1500, 900, "a", model.AuraApplied), hitEvent(2000, 900, "a")}, []int{0, 2}},
		{"exempt_other_aura", exempt, []model.Event{auraEvent(1000, 702, "a", model.AuraApplied), hitEvent(2000, 900, "a")}, []int{1}},
		// False blame: a new life needs its own warning; two hits closer than
		// min_reaction_ms are one warning (the stay is timed from the first);
		// no hit counts while locked or within lock_after_ms of the removal,
		// and the lock ends the stay. Hits before the lock still count.
		{"reaction_new_life", reaction, []model.Event{hitEvent(1000, 900, "a"), death(1100, "a"), hitEvent(2000, 900, "a"), hitEvent(3000, 900, "a")}, []int{3}},
		{"min_reaction", minReaction, []model.Event{hitEvent(1000, 900, "a"), hitEvent(1000, 900, "a"), hitEvent(1499, 900, "a"), hitEvent(2000, 900, "a")}, []int{3}},
		{"min_reaction_keeps_warning", minReaction, []model.Event{hitEvent(1000, 900, "a"), hitEvent(1400, 900, "a"), hitEvent(1800, 900, "a")}, []int{2}},
		{"lock_held", locked, []model.Event{auraEvent(500, 777, "a", model.AuraApplied), hitEvent(1000, 900, "a"), hitEvent(2000, 900, "a"), hitEvent(2000, 900, "b"), hitEvent(3000, 900, "b")}, []int{4}},
		{"lock_after", lockedPlain, []model.Event{auraEvent(500, 777, "a", model.AuraApplied), auraEvent(1000, 777, "a", model.AuraRemoved), hitEvent(2000, 900, "a"), hitEvent(2001, 900, "a")}, []int{3}},
		{"lock_ends_stay", locked, []model.Event{hitEvent(1000, 900, "a"), auraEvent(1500, 777, "a", model.AuraApplied), auraEvent(1600, 777, "a", model.AuraRemoved), hitEvent(2700, 900, "a"), hitEvent(3700, 900, "a")}, []int{4}},
		{"before_lock_counts", locked, []model.Event{hitEvent(1000, 900, "a"), hitEvent(2000, 900, "a"), auraEvent(2500, 777, "a", model.AuraApplied), hitEvent(3000, 900, "a")}, []int{1}},
	} {
		got := []int(nil)
		hits := cfg.AvoidableHits(tc.events, tc.m)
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
