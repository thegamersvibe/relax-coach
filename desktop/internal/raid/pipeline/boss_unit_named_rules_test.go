package pipeline

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Issue 165: a unit's name in the rules is a comment. With an English name on
// every listed boss and melee unit, a log in another language keeps the same
// units, damage, roles, scores and ranks as the English one, on every
// encounter that lists units.
func TestNamedRuleUnitsMatchByIDOnly(t *testing.T) {
	english := func(id int64) string { return fmt.Sprintf("English %d", id) }
	localized := func(id int64) string { return fmt.Sprintf("Lokal %d", id) }
	loaded := testConfig(t)
	named := loaded.Snapshot() // the lookups read a snapshot's own fields
	for _, e := range named.Encounters.Encounters {
		for _, units := range [][]cfg.CreatureSelector{e.BossUnits, e.MeleeUnits} {
			for i := range units {
				units[i].Name = english(units[i].ID)
			}
		}
	}
	tested := map[int64]bool{}
	for _, e := range named.Encounters.Encounters {
		if len(e.BossUnits)+len(e.MeleeUnits) == 0 {
			continue // the highest-health rule reads no name
		}
		tested[e.ID] = true
		t.Run(fmt.Sprint(e.ID), func(t *testing.T) {
			p := FightParams(named)
			for _, u := range append(p.BossUnits(e.ID), p.MeleeUnits(e.ID)...) {
				if u.ID == 0 || u.Name != "" {
					t.Errorf("selector %+v, want an id and no name", u)
				}
			}
			zone, size := int64(2981), int64(20)
			switch e.ID {
			case 478:
				zone, size = 329, 5
			case 3489:
				zone = 3052
			}
			tanks, dps := labelPlayers("T", 1, 0x511), labelPlayers("D", 4, 0x512)
			var ids []int64
			if len(e.BossUnits) == 0 {
				ids = append(ids, 990000) // the boss the highest-health rule picks
			}
			for _, u := range slices.Concat(e.BossUnits, e.MeleeUnits) {
				ids = append(ids, u.ID)
			}
			run := func(name func(int64) string) labelResult {
				k := labelKill{zone: zone, encounter: e.ID, encounterLabel: name(0), tanks: tanks, dps: dps, groupSize: size, shots: 28}
				for i, id := range ids {
					k.units = append(k.units, labelUnit{guid: fmt.Sprintf("Creature-0-0-0-0-%d-0000000%d", id, i+2), label: name(id), maxHP: 2000000 - int64(i)*100000, swing: 500, tank: tanks[0]})
				}
				return labelRunWith(t, named, k.log(t), e.ID)
			}
			en, lo := run(english), run(localized)
			if want := max(1, len(e.BossUnits)); len(en.BossUnits) != want || len(lo.BossUnits) != want {
				t.Errorf("boss units: English %v, localized %v, want %d", en.BossUnits, lo.BossUnits, want)
			}
			if !slices.Equal(en.BossUnits, lo.BossUnits) || !maps.Equal(en.Roles, lo.Roles) || !maps.Equal(en.Scores, lo.Scores) || !maps.Equal(en.Ranks, lo.Ranks) || !maps.Equal(en.BossDamage, lo.BossDamage) {
				t.Errorf("labels changed the result:\nEnglish   %+v\nlocalized %+v", en, lo)
			}
		})
	}
	for _, id := range []int64{478, 3339, 3340, 3345, 3489} {
		if !tested[id] {
			t.Errorf("encounter %d lists no unit", id)
		}
	}
}
