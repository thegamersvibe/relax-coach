package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// buiden r1 #11 (Astra TestAstraBaseParity): an ownerless pet followed by
// environmental damage. With main's #104 fight.go the slice's unknown-owner
// row and the event pivot agree (17), whatever the order.
func TestEventPivotEqualsSliceForOwnerlessPetAndEnvironment(t *testing.T) {
	for _, envFirst := range []bool{false, true} {
		p := mt.Player("Sample-One")
		p.Flags = 1
		pet := mt.Pet("Practice Unknown Pet", p)
		pet.OwnerID = ""
		enemy := mt.Creature("Practice Enemy", 45)
		env := mt.At(13000).Dst(p).Damage(1253, -1).Build()
		events := []model.Event{
			mt.At(11000).Src(p).Dst(enemy).Damage(100, -1).Build(),
			mt.At(12000).Src(pet).Dst(enemy).Damage(17, -1).Build(),
			env,
		}
		if envFirst {
			env.TimeMs = 11500
			events = []model.Event{events[0], env, events[1]}
		}
		in, _ := summonInput(t, events)
		rebind(t, &in)
		_, slice, part := encodeEvents(t, in, Events{})
		if slice == nil || part == nil {
			t.Fatal("pack lacks the fight slice or the event part")
		}
		got, want := eventTotals(part), sliceTotals(slice)
		if want[-1][0] != 17 || got[-1][0] != want[-1][0] {
			t.Fatalf("envFirst=%v: unknown-owner damage: pivot %v, slice %v", envFirst, got[-1], want[-1])
		}
		for who, v := range want {
			if got[who] != v {
				t.Fatalf("envFirst=%v: row %d: pivot %v, slice %v", envFirst, who, got[who], v)
			}
		}
	}
}
