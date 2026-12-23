package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Separate spawns share an NPC id, not a GUID. Neither the caster nor
// the unit named only in advanced data needs to take player damage.
func TestA02ListedPresence(t *testing.T) {
	a := model.Actor{ID: "Creature-0-0-0-0-21-a", Name: "Ivory Kite"}
	b := model.Actor{ID: "Creature-0-0-0-0-21-b", Name: a.Name}
	v := model.Actor{ID: "Vehicle-0-0-0-0-22-c", Name: "Gilded Carriage"}
	m := model.Actor{ID: "Creature-0-0-0-0-23-d", Name: "Brass Sentry"}
	events := []model.Event{
		{Kind: model.Damage, Src: alia, Dst: giant, InfoUnit: giant.ID, HPMax: model.Some(999)},
		{Kind: model.Absorb, Src: alia, Dst: a, Caster: v},
		{Kind: model.Absorb, Src: alia, Dst: a, Caster: m},
		{InfoUnit: b.ID, HP: model.Some(1)},
	}
	p := params()
	p.MeleeUnits = func(int64) []CreatureSelector { return []CreatureSelector{{ID: 23}} }
	for _, tc := range []struct {
		name  string
		rules []CreatureSelector
		want  []string
	}{
		{"all absent", []CreatureSelector{{ID: 24}}, nil},
		{"one absent", []CreatureSelector{{ID: 24}, {ID: 21}, {ID: 22}}, []string{a.ID, b.ID, v.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.BossUnits = func(int64) []CreatureSelector { return tc.rules }
			for range 2 {
				f := model.Fight{Boss: true, Events: events, Players: []model.Actor{alia}}
				for _, input := range [][]model.Event{events, bossEvidence(f)} {
					f.Events, f.BossUnits, f.MeleeUnits = input, nil, nil
					selectBosses(&f, p)
					if !slices.Equal(f.BossUnits, tc.want) || !slices.Equal(f.MeleeUnits, []string{m.ID}) {
						t.Errorf("boss=%v melee=%v; want %v and %v", f.BossUnits, f.MeleeUnits, tc.want, m.ID)
					}
				}
				slices.Reverse(events)
			}
		})
	}
}
