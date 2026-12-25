package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// boulderHit is a hit of spell 900 from the unit src on player dst.
func boulderHit(at int64, src, dst string, amount int64) model.Event {
	return model.Event{TimeMs: at, Kind: model.Damage, SpellID: 900, Src: model.Actor{ID: src}, Dst: model.Actor{ID: dst}, Amount: model.Some(amount)}
}

// B1 one_per_source: one admitted hit per (spell, source unit, player) per
// fight. The source id is the full creature GUID, so two boulders (two spawn
// ids) are two keys.
func TestAvoidableHitsOnePerSource(t *testing.T) {
	t.Parallel()
	once := cfg.Mechanic{ID: "boulder", Spell: cfg.Spell{ID: 900}, Avoidable: true, OnePerSource: true}
	plain := once
	plain.OnePerSource = false
	const (
		b1 = "Creature-0-0-0-0-263934-00000001"
		b2 = "Creature-0-0-0-0-263934-00000002"
	)
	died := model.Event{TimeMs: 3000, Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}
	rez := model.Event{TimeMs: 3500, Kind: model.Resurrect, Src: model.Actor{ID: "h"}, Dst: model.Actor{ID: "a"}}
	alive := model.Event{TimeMs: 4000, Kind: model.Heal, Src: model.Actor{ID: "h"}, Dst: model.Actor{ID: "a"}, Amount: model.Some(1)}
	for _, tc := range []struct {
		name   string
		m      cfg.Mechanic
		events []model.Event
		want   []int
	}{
		// T2.1: the same boulder, the same player, 250 ms apart: one hit.
		{"same_boulder", once, []model.Event{boulderHit(1000, b1, "a", 300), boulderHit(1250, b1, "a", 200)}, []int{0}},
		// T2.3: two boulders, the same player: two hits.
		{"two_boulders", once, []model.Event{boulderHit(1000, b1, "a", 300), boulderHit(1250, b2, "a", 200)}, []int{0, 1}},
		// The key is per player: one boulder through two players charges both.
		{"two_players", once, []model.Event{boulderHit(1000, b1, "a", 300), boulderHit(1010, b1, "b", 300), boulderHit(1250, b1, "a", 200)}, []int{0, 1}},
		// The key holds for the whole fight, not only a short window.
		{"same_boulder_later", once, []model.Event{boulderHit(1000, b1, "a", 300), boulderHit(9000, b1, "a", 200)}, []int{0}},
		// T2.4: without the flag every hit counts, as before.
		{"flag_off", plain, []model.Event{boulderHit(1000, b1, "a", 300), boulderHit(1250, b1, "a", 200)}, []int{0, 1}},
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
	// A corpse hit never uses up the key: the corpse line is excluded first,
	// so the same boulder's next contact on the living player is admitted.
	t.Run("corpse_hit_keeps_key", func(t *testing.T) {
		evs := []model.Event{died, boulderHit(3200, b1, "a", 300), rez, alive, boulderHit(4500, b1, "a", 200)}
		got := cfg.AvoidableHits(evs, once, nil)
		if got[1] || !got[4] {
			t.Fatalf("corpse hit admitted or used up the key: %v", got)
		}
	})
}

// one_per_source belongs to avoidable per-spell mechanics only: refused on
// a non-avoidable mechanic and on a carrier mechanic, loaded on an avoidable
// one.
func TestOnePerSourceValidation(t *testing.T) {
	t.Parallel()
	mech := func(i int, edit func(map[string]any)) func(map[string]any) {
		return func(r map[string]any) { edit(r["mechanics"].([]any)[i].(map[string]any)) }
	}
	for _, tc := range []struct {
		name, field string
		edit        func(map[string]any)
	}{
		{"not_avoidable", "mechanics[0].one_per_source", mech(0, func(m map[string]any) { m["avoidable"] = false; m["one_per_source"] = true })},
		{"carrier", "mechanics[1].one_per_source", mech(1, func(m map[string]any) { m["one_per_source"] = true })},
		{"valid", "", mech(0, func(m map[string]any) { m["one_per_source"] = true })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "encounters-enabled.json", func(d map[string]any) { r := carrierRule(); tc.edit(r); d["encounters"] = []any{r} })
			if tc.field == "" {
				e, ok := load(t, dir).Encounter(77)
				if !ok || !e.Mechanics[0].OnePerSource || e.Mechanics[1].OnePerSource {
					t.Fatalf("loaded %+v", e)
				}
				return
			}
			refusedField(t, dir, "encounters-enabled.json", "encounters[0]."+tc.field)
		})
	}
}

// The shipped Boulder Toss carries the flag; no other mechanic does.
func TestShippedOnePerSourceOnlyBoulderToss(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{478, 3337, 3338, 3339, 3340, 3341, 3342, 3344, 3345, 3349, 3487, 3489, 3490, 3491} {
		e, ok := c.Encounter(id)
		if !ok {
			t.Fatalf("encounter %d missing", id)
		}
		for _, m := range e.Mechanics {
			if want := m.ID == "hyjal-battalion-boulder-toss"; m.OnePerSource != want {
				t.Errorf("%d %s one_per_source %v", id, m.ID, m.OnePerSource)
			}
		}
	}
}
