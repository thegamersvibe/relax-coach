package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// An Unowned creature keeps its enemy row only on hostile NPC evidence: an
// eligible debuff event whose destination flags say NPC type (0x800, no
// other type bit), NPC control (0x200 only) and hostile reaction (0x40). TYPE_NPC
// alone says what the unit is, not who controls it, so a player-controlled,
// doubly controlled, neutral or friendly observation is no evidence. Every
// case runs through fights.Build and asserts the unit is (or is not) listed in
// Unowned, so the override path is the one exercised.
func TestAurasUnownedNPCEvidenceNeedsNPCControlAndHostile(t *testing.T) {
	p := mt.Player("Sample-One")
	p.Flags = 0x511
	unit := mt.Creature("Synthetic Switcher", 46)
	vehicle := model.Actor{ID: "Vehicle-0-0-0-0-48-0000000001", Name: "Synthetic Engine"}
	const npcOwner = "Creature-0-0-0-0-49-0000000001"
	// aura builds an extra same-GUID aura event at +1500.
	aura := func(dst model.Actor, flags uint32, kind model.Kind, spell int64, auraType, owner string) model.Event {
		dst.Flags, dst.OwnerID = flags, owner
		return model.Event{TimeMs: 11500, Kind: kind, Src: p, Dst: dst, SpellID: spell, SpellName: "Synthetic Aura", AuraType: auraType}
	}
	type want struct {
		row     bool
		unowned bool
	}
	for _, tc := range []struct {
		name  string
		dst   model.Actor
		flags [2]uint32 // applied, removed
		extra func(model.Actor) []model.Event
		want  want
	}{
		// Blocking item 1: TYPE_NPC without NPC control or hostile reaction.
		{"guardian then NPC type under player control", unit, [2]uint32{0x2148, 0x948}, nil, want{false, true}},
		{"pet then NPC type under player control", unit, [2]uint32{0x1148, 0x948}, nil, want{false, true}},
		{"guardian then NPC type with both control bits", unit, [2]uint32{0x2148, 0xb48}, nil, want{false, true}},
		{"guardian then neutral NPC", unit, [2]uint32{0x2148, 0xa28}, nil, want{false, true}},
		// Non-blocking: the three surviving evidence-rule variants.
		{"guardian bit beside the NPC bit", unit, [2]uint32{0x2a48, 0x2a48}, nil, want{false, true}},
		{"pet then friendly NPC", unit, [2]uint32{0x1148, 0xa18}, nil, want{false, true}},
		{"pet with a hostile NPC BUFF", unit, [2]uint32{0x1248, 0x1248}, func(d model.Actor) []model.Event {
			return []model.Event{aura(d, 0xa48, model.AuraApplied, 60, "BUFF", "")}
		}, want{false, true}},
		{"pet with an owner-tagged hostile NPC DEBUFF", unit, [2]uint32{0x1248, 0x1248}, func(d model.Actor) []model.Event {
			return []model.Event{aura(d, 0xa48, model.AuraRefresh, 50, "DEBUFF", npcOwner)}
		}, want{false, true}},
		// Controls: real hostile NPC evidence still keeps the row.
		{"guardian then hostile NPC", unit, [2]uint32{0x2148, 0xa48}, nil, want{true, true}},
		{"hostile NPC then guardian", unit, [2]uint32{0xa48, 0x2148}, nil, want{true, true}},
		{"Vehicle- GUID, hostile NPC then friendly pet-type", vehicle, [2]uint32{0xa48, 0x1118}, nil, want{true, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := []model.Event{mt.At(10500).Src(p).Dst(tc.dst).Damage(100, -1).Build()}
			es = append(es, debuffAt(11000, model.AuraApplied, p, tc.dst, tc.flags[0]))
			if tc.extra != nil {
				es = append(es, tc.extra(tc.dst)...)
			}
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
					t.Fatalf("enemy rows %+v (Unowned=%v); want none", d.Enemies, f.Unowned)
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
