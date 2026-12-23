package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.12.0, fix 3: when the last tick of a ground effect lands, the log
// writes the aura's removal first and the damage 0 to 1 ms later. A hit at
// most 50 ms after the removal is still that stay's tick, with the full
// warning time behind it. Anything later, a fresh application, a death or a
// lock starts a new stay.
func TestAvoidableHitsLastTick(t *testing.T) {
	t.Parallel()
	ms := func(v int64) *int64 { return &v }
	pool := cfg.Mechanic{ID: "pool", Spell: cfg.Spell{ID: 900}, Avoidable: true, ReactionMs: ms(2000)}
	warned := pool
	warned.ReactionMs, warned.MinReactionMs = ms(3000), ms(1500)
	locked := pool
	locked.LockAuras, locked.LockAfterMs = []int64{777}, ms(10)
	own := pool // the exempt aura is the effect's own
	own.ExemptAura, own.ExemptAfterMs = 900, ms(100)
	hit := func(at int64) model.Event { return hitEvent(at, 900, "a") }
	aura := func(at int64, k model.Kind) model.Event { return auraEvent(at, 900, "a", k) }
	died := model.Event{TimeMs: 2000, Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	for _, tc := range []struct {
		name   string
		m      cfg.Mechanic
		events []model.Event
		want   []int
	}{
		{"0ms", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), hit(2000)}, []int{2}},
		{"1ms", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), hit(2001)}, []int{2}},
		{"50ms", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), hit(2050)}, []int{2}},
		{"51ms", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), hit(2051)}, nil},
		{"new_application", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), aura(2000, model.AuraApplied), hit(2001)}, nil},
		{"death", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), died, hit(2001)}, nil},
		{"lock", locked, []model.Event{hit(1000), aura(2000, model.AuraRemoved), auraEvent(2000, 777, "a", model.AuraApplied), auraEvent(2000, 777, "a", model.AuraRemoved), hit(2011)}, nil},
		{"first_contact_stays_free", pool, []model.Event{aura(2000, model.AuraRemoved), hit(2001)}, nil},
		{"early_tick_stays_free", warned, []model.Event{hit(1000), aura(2000, model.AuraRemoved), hit(2001)}, nil},
		{"full_warning", warned, []model.Event{hit(1000), hit(2000), aura(3000, model.AuraRemoved), hit(3001)}, []int{3}},
		// The stay is over after its last tick: a hit a second later, with no
		// application line, is a first contact again.
		{"after_the_last_tick", pool, []model.Event{hit(1000), aura(2000, model.AuraRemoved), hit(2001), hit(3001), hit(4001)}, []int{2, 4}},
		// Another player's removal is not his.
		{"other_player", pool, []model.Event{hit(1000), auraEvent(1500, 900, "b", model.AuraRemoved), hit(2000)}, []int{2}},
		// An exempt aura of the same spell is still read: just removed, free.
		{"own_exempt_aura", own, []model.Event{hit(1000), aura(1100, model.AuraApplied), aura(2000, model.AuraRemoved), hit(2001)}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := cfg.AvoidableHits(tc.events, tc.m, nil)
			var idx []int
			for i := range tc.events {
				if got[i] {
					idx = append(idx, i)
				}
			}
			if !reflect.DeepEqual(idx, tc.want) {
				t.Fatalf("admitted %v, want %v", idx, tc.want)
			}
		})
	}
}
