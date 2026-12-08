package logfmt_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// These are collection shapes, not player snapshots. Every scalar and identifier
// below is SYNTHETIC. The flat widths include the event token, not the timestamp;
// nested commas mean they do not equal the decoder's 34 top-level fields.
// See docs/raid/COMBATANT-INFO.md. Equal flat widths need not mean equal layouts.
func TestCombatantFieldMapSyntheticWidths(t *testing.T) {
	cases := []struct {
		name                  string
		width, talents, auras int
		triples, singletons   []int // zero-based gear tuple ordinals, not game slots
	}{
		{"189a", 189, 19, 1, nil, []int{8}},
		{"194a", 194, 19, 2, []int{6}, []int{0, 7, 14, 15}},
		{"195a", 195, 19, 0, []int{4, 7, 9, 15}, []int{2}},
		{"195b", 195, 19, 3, nil, nil},
		{"195c", 195, 19, 3, nil, []int{8}},
		{"199a", 199, 18, 4, []int{4, 9}, []int{15}},
		{"199b", 199, 21, 0, []int{4, 6, 9}, nil},
		{"201a", 201, 18, 4, []int{4, 8, 15}, nil},
		{"202a", 202, 18, 3, []int{4, 6, 7, 9, 17}, nil},
		{"204a", 204, 19, 4, []int{4, 7, 15}, nil},
		{"206a", 206, 19, 2, []int{4, 6, 7, 8, 9, 15, 16}, nil},
		{"208a", 208, 15, 8, []int{4, 6, 7, 9, 17}, nil},
		{"208b", 208, 18, 5, []int{4, 6, 7, 9, 17}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Build the wire independently of fixture.Combatant: a shared writer
			// offset must not make a broken decoder appear correct.
			want := model.Combatant{PlayerID: "Player-0-00000001"}
			raw := []string{"COMBATANT_INFO", want.PlayerID}
			for i := 0; i < 24; i++ {
				n := int64(1201 + i)
				want.Stats = append(want.Stats, n)
				raw = append(raw, fmt.Sprint(n))
			}
			var talents []string
			for i := 0; i < tc.talents; i++ {
				v := [3]int64{int64(910001 + i), int64(920001 + i), int64(i%5 + 1)}
				want.Talents = append(want.Talents, v)
				talents = append(talents, fmt.Sprintf("(%d,%d,%d)", v[0], v[1], v[2]))
			}
			raw = append(raw, "["+strings.Join(talents, ",")+"]", "(7101,7102,7103,7104)")

			var gear []string
			for i := 0; i < 19; i++ {
				g := model.GearSlot{ItemID: int64(810001 + i), ItemLevel: int64(51 + i), Extra: []string{"()", "()", "()"}}
				for _, ordinal := range tc.triples {
					if ordinal == i {
						g.Extra[0] = fmt.Sprintf("(%d,%d,%d)", 6101+i, 6201+i, 6301+i)
					}
				}
				for _, ordinal := range tc.singletons {
					if ordinal == i {
						g.Extra[1] = fmt.Sprintf("(%d)", 64001+i)
					}
				}
				want.Gear = append(want.Gear, g)
				gear = append(gear, fmt.Sprintf("(%d,%d,%s,%s,%s)", g.ItemID, g.ItemLevel, g.Extra[0], g.Extra[1], g.Extra[2]))
			}
			raw = append(raw, "["+strings.Join(gear, ",")+"]")

			var auras []string
			for i := 0; i < tc.auras; i++ {
				a := model.Aura{CasterID: fmt.Sprintf("Player-0-%08X", i+2), SpellID: int64(930001 + i), Stacks: int64(i + 1)}
				if i == 0 {
					a.CasterID = "Pet-0-0-0-0-5001-000000000001"
				}
				want.Auras = append(want.Auras, a)
				auras = append(auras, a.CasterID, fmt.Sprint(a.SpellID), fmt.Sprint(a.Stacks))
			}
			raw = append(raw, "["+strings.Join(auras, ",")+"]", "7201", "7202", "7203", "7204")
			if len(raw) != 34 {
				t.Fatalf("synthetic top-level width = %d, want 34", len(raw))
			}
			// No quoted commas occur in these synthetic records. Empty tuples
			// and an empty aura list each still occupy one flat token.
			if got := strings.Count(strings.Join(raw, ","), ",") + 1; got != tc.width {
				t.Fatalf("synthetic flat width = %d, want %d", got, tc.width)
			}
			fields := make([]fixture.Field, len(raw)-1)
			for i, s := range raw[1:] {
				fields[i] = fixture.Field(s)
			}
			events, report := decode(line(t, "COMBATANT_INFO", fields...))
			balanced(t, report)
			if len(events) != 1 || report.Parsed != 1 || report.LinesRead != 1 || report.EventCounts["COMBATANT_INFO"] != 1 {
				t.Fatalf("synthetic record not decoded: events=%d report=%+v", len(events), report)
			}
			e := events[0]
			if e.Kind != model.CombatantInfo || e.Info == nil {
				t.Fatal("missing combatant payload")
			}
			got := e.Info
			if got.PlayerID != want.PlayerID {
				t.Error("f[1] player ID changed")
			}
			if !reflect.DeepEqual(got.Stats, want.Stats) {
				t.Error("f[2:26] numeric positions changed (stat names remain unverified)")
			}
			if !reflect.DeepEqual(got.Talents, want.Talents) {
				t.Error("f[26] talent triples changed (member meanings remain unverified)")
			}
			if !reflect.DeepEqual(got.Gear, want.Gear) {
				t.Error("f[28] gear IDs, levels, ordering or opaque extras changed")
			}
			if !reflect.DeepEqual(got.Auras, want.Auras) {
				t.Error("f[29] aura caster/spell/stack triples changed")
			}
			if !reflect.DeepEqual(e.Raw, raw) || !reflect.DeepEqual(got.Raw, raw) {
				t.Error("top-level raw fields changed, including f[27] and f[30:34]")
			}
		})
	}
}
