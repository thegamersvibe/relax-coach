package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// What the second run starts with after leaving the first: the buffs read
// outside since the exit, never those read inside. PrepSeed names the lines
// that opened them, so the worker's copy can carry them.
func TestPrepSeedAcrossRuns(t *testing.T) {
	const flask, elixir = 900101, 900102
	p := params()
	p.PrepAuraCategories = map[int64]string{flask: "flask", elixir: "elixir"}
	aura := func(kind model.Kind, id int64) model.Event {
		return model.Event{Kind: kind, Src: alia, Dst: alia, SpellID: id, AuraType: "BUFF"}
	}
	zone := func(id, diff int64) model.Event { return modeltest.At(0).Zone(id, "Zone", diff).Build() }
	header := model.Event{Kind: model.Header}
	pull := func(id, inst int64) []model.Event {
		a, b := modeltest.Encounter(model.Encounter{ID: id, Name: giant.Name, InstanceID: model.Some(inst), Difficulty: 2, GroupSize: 5, Success: model.Some(1), FightMs: model.Some(50000)}, 0, 0)
		return []model.Event{a, modeltest.At(0).Info(model.Combatant{PlayerID: alia.ID}).Build(), modeltest.At(0).Src(alia).Dst(giant).Damage(100, -1).Build(), b}
	}
	on, off := aura(model.AuraApplied, flask), aura(model.AuraRemoved, flask)
	drink := aura(model.AuraApplied, elixir)
	for _, tc := range []struct {
		name string
		gap  []model.Event // between the first pull of 42 and the zone-in to 43
		seed []int         // the gap lines that open the second run
		want []int64
	}{
		{"outside", []model.Event{zone(0, 0), on, drink}, []int{1, 2}, []int64{flask, elixir}},
		{"inside", []model.Event{on, zone(0, 0)}, nil, nil},
		{"inside and outside", []model.Event{on, zone(0, 0), drink}, []int{2}, []int64{elixir}},
		{"removed outside", []model.Event{zone(0, 0), on, off}, nil, nil},
		{"header", []model.Event{zone(0, 0), on, header}, nil, nil},
		{"back by zone", []model.Event{zone(0, 0), on, zone(42, 2), zone(0, 0)}, nil, nil},
		{"back by pull", append(append([]model.Event{zone(0, 0), on}, pull(8, 42)...), zone(0, 0)), nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{zone(42, 2)}, pull(7, 42)...)
			first := len(es)
			es = append(append(es, tc.gap...), zone(43, 2))
			es = append(es, pull(9, 43)...)
			for i := range es {
				es[i].TimeMs, es[i].Offset, es[i].Len = int64(1000*(i+1)), int64(100*i), 100
			}
			runs := build(t, es, p).Runs
			if len(runs) != 2 || len(runs[1].Fights) != 1 {
				t.Fatalf("runs=%d", len(runs))
			}
			var seed [][2]int64
			for _, i := range tc.seed {
				seed = append(seed, [2]int64{int64(100 * (first + i)), 100})
			}
			if got := runs[1].PrepSeed; !reflect.DeepEqual(got, seed) {
				t.Errorf("seed lines %v, want %v", got, seed)
			}
			if got := runs[1].Fights[0].PrepAuras[alia.ID]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("buffs at the pull %v, want %v", got, tc.want)
			}
			if len(runs[0].PrepSeed) != 0 {
				t.Errorf("the first run inherits %v", runs[0].PrepSeed)
			}
		})
	}
}
