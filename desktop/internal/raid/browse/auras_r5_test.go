package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// auraBuilt runs synthetic events through the real fight builder (fights.Build
// and its actor resolver), so Owners and Unowned are the engine's, not a
// hand-built fight's. The encounter starts at 10000 ms.
func auraBuilt(t *testing.T, events []model.Event) (Night, model.Fight) {
	t.Helper()
	in, _ := summonInput(t, events)
	return Night{Players: in.Result.Roster}, in.Result.Fights[0]
}

func debuffAt(at int64, kind model.Kind, src, dst model.Actor, flags uint32) model.Event {
	dst.Flags = flags
	return model.Event{TimeMs: at, Kind: kind, Src: src, Dst: dst, SpellID: 50, SpellName: "Synthetic Aura 50", AuraType: "DEBUFF"}
}

// A creature that switches sides (mind control, charm) logs its friendly
// events with TYPE_PET (0x1118). fights.Build records that pet-type
// observation, finds no player owner and lists the creature in Unowned; the
// writer must still keep its enemy row when it also has hostile NPC evidence
// (0xa48). Unresolved pet-only or guardian-only units, resolved pets and Pet-
// GUIDs stay excluded.
func TestAurasSideSwitchingCreatureThroughFightBuild(t *testing.T) {
	p := mt.Player("Sample-One")
	p.Flags = 0x511
	unit := mt.Creature("Synthetic Switcher", 46)
	pet := mt.Pet("Synthetic Companion", p)
	pet.OwnerID = ""
	type want struct {
		row     bool
		unowned bool
	}
	for _, tc := range []struct {
		name  string
		dst   model.Actor
		flags [2]uint32 // applied, removed
		extra []model.Event
		want  want
	}{
		{"hostile then friendly pet-type", unit, [2]uint32{0xa48, 0x1118}, nil, want{true, true}},
		{"friendly pet-type then hostile", unit, [2]uint32{0x1118, 0xa48}, nil, want{true, true}},
		{"pet-type only on a damage event", unit, [2]uint32{0xa48, 0xa48}, []model.Event{mt.At(11500).Src(model.Actor{ID: unit.ID, Name: unit.Name, Flags: 0x1118}).Dst(mt.Creature("Synthetic Target", 47)).Damage(5, -1).Build()}, want{true, true}},
		{"reaction flip without pet type", unit, [2]uint32{0xa48, 0xa18}, nil, want{true, false}},
		{"unresolved hostile pet only", unit, [2]uint32{0x1248, 0x1248}, nil, want{false, true}},
		{"unresolved hostile guardian only", unit, [2]uint32{0x2248, 0x2248}, nil, want{false, true}},
		{"pet-type bits beside the NPC bit", unit, [2]uint32{0x1a48, 0x1a48}, nil, want{false, true}},
		{"unresolved pet with zero-flag aura events", unit, [2]uint32{0, 0}, []model.Event{mt.At(11500).Src(model.Actor{ID: unit.ID, Name: unit.Name, Flags: 0x1118}).Dst(mt.Creature("Synthetic Target", 47)).Damage(5, -1).Build()}, want{false, true}},
		{"resolved pet", unit, [2]uint32{0xa48, 0x1118}, []model.Event{mt.At(11500).Src(model.Actor{ID: unit.ID, Name: unit.Name, Flags: 0x1111, OwnerID: p.ID}).Dst(mt.Creature("Synthetic Target", 47)).Damage(5, -1).Build()}, want{false, false}},
		{"Pet- GUID", pet, [2]uint32{0xa48, 0x1118}, nil, want{false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := []model.Event{mt.At(10500).Src(p).Dst(tc.dst).Damage(100, -1).Build()}
			es = append(es, debuffAt(11000, model.AuraApplied, p, tc.dst, tc.flags[0]))
			es = append(es, tc.extra...)
			es = append(es, debuffAt(12000, model.AuraRemoved, p, tc.dst, tc.flags[1]))
			n, f := auraBuilt(t, es)
			unowned := false
			for _, id := range f.Unowned {
				unowned = unowned || id == tc.dst.ID
			}
			if unowned != tc.want.unowned {
				t.Fatalf("fights.Build Unowned=%v Owners=%v; want listed=%v", f.Unowned, f.Owners, tc.want.unowned)
			}
			d, _ := writeAuraTest(t, Auras{}, n, f)
			if !tc.want.row {
				if len(d.Enemies) != 0 {
					t.Fatalf("enemy rows %+v; want none", d.Enemies)
				}
				return
			}
			if len(d.Enemies) != 1 || d.Enemies[0].Name != tc.dst.Name || len(d.Enemies[0].Auras) != 1 {
				t.Fatalf("enemy rows %+v (Unowned=%v); want one row for %s", d.Enemies, f.Unowned, tc.dst.Name)
			}
			got := d.Enemies[0].Auras[0]
			if got.UptimeMs != 1000 || got.Applications != 1 || got.OpenAtStart || !reflect.DeepEqual(got.Intervals, []int64{1000, 2000}) {
				t.Fatalf("debuff %+v; want UptimeMs 1000, 1 application, intervals [1000 2000]", got)
			}
		})
	}
}
