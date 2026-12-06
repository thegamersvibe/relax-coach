package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestSummonOwnershipRequiresPlayerRoot(t *testing.T) {
	first := modeltest.Creature("Invented First Summon", 91)
	second := modeltest.Creature("Invented Second Summon", 92)
	for _, tc := range []struct {
		name string
		root model.Actor
		late bool
	}{
		{"npc", giant, false},
		{"player", alia, false},
		{"latePlayer", alia, true},
		{"cycle", second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, selected := range []bool{false, true} {
				p := params()
				p.DetailsFor = func(model.Fight) bool { return selected }
				es := boss(7, 1000)
				root := model.Event{TimeMs: 1004, Kind: model.Summon, Src: tc.root, Dst: first}
				chain := model.Event{TimeMs: 1005, Kind: model.Summon, Src: first, Dst: second}
				hit := modeltest.At(1006).Src(second).Dst(giant).Damage(17, -1).Build()
				if tc.late {
					// The upstream summon arrives after the fight is already closed.
					root.TimeMs = 60001
					es = append(es[:4], chain, hit, es[4], model.Event{TimeMs: 60000}, root)
				} else {
					es = append(es[:4], root, chain, hit, es[4])
				}
				r := only(t, build(t, es, p))
				f := r.Fights[0]
				want := map[string]string{}
				if tc.root.ID == alia.ID {
					want[first.ID], want[second.ID] = alia.ID, alia.ID
				}
				if !reflect.DeepEqual(f.Owners, want) || len(f.Unowned) != 0 {
					t.Fatalf("selected=%v owners=%v unowned=%v", selected, f.Owners, f.Unowned)
				}
				if selected {
					amount := int64(100)
					if tc.root.ID == alia.ID {
						amount += 17
					}
					if r.Details[0].Timelines[alia.ID].DamageDone != amount {
						t.Fatal("chain attribution did not repair closed detail")
					}
				}
			}
		})
	}
}

func TestOwnerEvidenceDoesNotInventPetType(t *testing.T) {
	for _, flags := range []uint32{0, 0x1000, 0x2000} {
		ward := modeltest.Creature("Invented Owner Claim", 93)
		ward.Flags = flags
		es := boss(7, 1000)
		es = append(es[:4], model.Event{TimeMs: 1004, Kind: model.Summon, Src: alia, Dst: ward},
			model.Event{TimeMs: 1005, InfoUnit: ward.ID, InfoOwnerID: giant.ID},
			model.Event{TimeMs: 1006, Src: model.Actor{ID: ward.ID}}, es[4])
		f := only(t, build(t, es, params())).Fights[0]
		if len(f.Owners) != 0 {
			t.Fatal("higher-priority NPC owner did not supersede player summon")
		}
		if flags == 0 && len(f.Unowned) != 0 || flags != 0 && !reflect.DeepEqual(f.Unowned, []string{ward.ID}) {
			t.Fatalf("pet evidence must be type-based and survive later cleared flags: flags=%x unowned=%v", flags, f.Unowned)
		}
	}
}
