package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// What the second run starts with after leaving the first: the buffs read
// outside since the exit, never those read inside. PrepSeed names the lines
// that opened them, so the worker's copy can carry them: only those of players
// in the run's own pulls. A header drops what an earlier run handed over, even
// when the run it was handed to never read a line.
func TestPrepSeedAcrossRuns(t *testing.T) {
	const flask, elixir, flask2 = 900101, 900102, 900103
	p := params()
	p.PrepAuraCategories = map[int64]string{flask: "flask", elixir: "elixir", flask2: "flask"}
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
	stranger := on
	stranger.Src, stranger.Dst = bram, bram // in no pull
	given, taken := on, off                 // Alia's buff, by Bram
	given.Src, taken.Src = bram, bram
	broken, other := taken, aura(model.AuraApplied, flask2)
	broken.Kind, other.Src = model.AuraBroken, model.Actor{} // the log names no caster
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
		{"a stranger outside", []model.Event{zone(0, 0), stranger, on}, []int{2}, []int64{flask}},
		{"given by another player", []model.Event{zone(0, 0), given}, nil, nil},
		{"her own, then given again", []model.Event{zone(0, 0), on, given}, nil, nil},
		{"given, then her own", []model.Event{zone(0, 0), given, on}, []int{2}, []int64{flask}},
		{"her own, removed by another", []model.Event{zone(0, 0), on, taken}, nil, nil},
		{"her own, broken by another", []model.Event{zone(0, 0), on, broken}, nil, nil},
		{"her own, replaced by a flask without a caster", []model.Event{zone(0, 0), on, drink, other}, []int{2}, []int64{elixir}},
		{"zone line in, header", []model.Event{zone(0, 0), on, zone(43, 2), header}, nil, nil},
		{"zone line in, exit, header", []model.Event{zone(0, 0), on, zone(43, 2), zone(0, 0), header}, nil, nil},
		// The header keeps what was read after the hand-over: it ends no run.
		{"zone line in, exit, flask, header", []model.Event{zone(0, 0), drink, zone(43, 2), zone(0, 0), on, header}, []int{4}, []int64{flask}},
		{"back by zone", []model.Event{zone(0, 0), on, zone(42, 2), zone(0, 0)}, nil, nil},
		{"back by pull", append(append([]model.Event{zone(0, 0), on}, pull(8, 42)...), zone(0, 0)), nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{zone(42, 2)}, pull(7, 42)...)
			first := len(es)
			es = append(append(es, tc.gap...), zone(43, 2))
			es = append(append(es, pull(9, 43)...), pull(10, 43)...) // two pulls, one seed
			for i := range es {
				es[i].TimeMs, es[i].Offset, es[i].Len = int64(1000*(i+1)), int64(100*i), 100
			}
			runs := build(t, es, p).Runs
			if len(runs) != 2 || len(runs[1].Fights) != 2 {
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
	// A header that ends the second run does so after its last pull.
	es := append(append([]model.Event{zone(42, 2)}, pull(7, 42)...), zone(0, 0), on, zone(43, 2))
	es = append(es, pull(9, 43)[:3]...)
	es = append(es, header)
	for i := range es {
		es[i].TimeMs, es[i].Offset, es[i].Len = int64(1000*(i+1)), int64(100*i), 100
	}
	es[len(es)-1].TimeMs += p.ReentryGapMs
	runs := build(t, es, p).Runs
	if len(runs) != 2 || len(runs[1].Fights) != 1 {
		t.Fatalf("open pull: runs=%d", len(runs))
	}
	if got := runs[1].Fights[0].PrepAuras[alia.ID]; !reflect.DeepEqual(got, []int64{flask}) {
		t.Errorf("open pull: buffs %v, want the flask", got)
	}
	// Bram pulls first, Alia only later: her line is kept too.
	first := pull(9, 43)
	first[1].Info.PlayerID, first[2].Src = bram.ID, bram
	es = append(append([]model.Event{zone(42, 2)}, pull(7, 42)...), zone(0, 0), on, zone(43, 2))
	es = append(append(es, first...), pull(10, 43)...)
	for i := range es {
		es[i].TimeMs, es[i].Offset, es[i].Len = int64(1000*(i+1)), int64(100*i), 100
	}
	runs = build(t, es, p).Runs
	if len(runs) != 2 || len(runs[1].Fights) != 2 {
		t.Fatalf("later pull: runs=%d", len(runs))
	}
	if got, want := runs[1].PrepSeed, [][2]int64{{600, 100}}; !reflect.DeepEqual(got, want) {
		t.Errorf("later pull: seed lines %v, want %v", got, want)
	}
}
