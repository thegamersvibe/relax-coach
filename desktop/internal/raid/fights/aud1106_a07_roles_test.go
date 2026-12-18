package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Keep a large isolated hit in the denominator. It is not a second hold.
// The other unit's holder is independently proved by five straight attempts.
func TestA07IsolatedSwingAndSecondHolder(t *testing.T) {
	first, second := giant, mt.Creature("Copper Sentry", 88)
	first.Flags, second.Flags = 0x40, 0x40
	p := shareRuleParams(params())
	for _, multi := range []bool{false, true} {
		for _, more := range []bool{false, true} {
			f := model.Fight{Boss: true, BossUnits: []string{first.ID}, Players: []model.Actor{alia, bram, cato}, Roles: map[string]string{}}
			for _, a := range f.Players {
				f.Events = append(f.Events, mt.At(1).Src(a).Dst(first).Damage(3, -1).Build())
			}
			for j := range 12 {
				f.Events = append(f.Events, mt.At(int64(j+2)).Src(first).Dst(bram).Damage(5, -1).Landed().Build())
			}
			f.Events = append(f.Events, mt.At(20).Src(first).Dst(alia).Damage(30, -1).Landed().Build())
			if more {
				f.Events = append(f.Events, mt.At(21).Src(first).Dst(alia).Miss("DODGE").Sub(model.SubSwingMissed).Build())
			}
			want := map[string]string{alia.ID: "dps", bram.ID: "tank", cato.ID: "dps"}
			if more {
				want[alia.ID] = "tank"
			}
			if multi {
				f.MeleeUnits = []string{second.ID}
				want[cato.ID] = "tank"
				for j := range 5 {
					f.Events = append(f.Events, mt.At(int64(30+j)).Src(second).Dst(cato).Damage(1, -1).Landed().Build())
				}
			}
			f = tankClassFight(f)
			makeDetail(f, p)
			compact := collectRoleEvidence(f.Events).measured(f, p)
			if !sameRoles(f.Roles, want) || !sameRoles(compact, want) {
				t.Errorf("multi=%v corroborated=%v: detail %v / compact %v, want %v", multi, more, f.Roles, compact, want)
			}
		}
	}
}

// A mixed-target timestamp cannot establish which player got the fifth
// straight swing. Neither actor order nor delivery order proves it.
func TestA07AmbiguousHold(t *testing.T) {
	first, second := giant, mt.Creature("Zinc Sentry", 87)
	first.Flags, second.Flags = 0x40, 0x40
	for _, reversePlayers := range []bool{false, true} {
		for _, reverseEvents := range []bool{false, true} {
			for _, other := range []bool{false, true} {
				f := model.Fight{Boss: true, BossUnits: []string{first.ID, second.ID}, Roles: map[string]string{}, Players: []model.Actor{alia, bram, cato}}
				if reversePlayers {
					slices.Reverse(f.Players)
				}
				f.Events = []model.Event{mt.At(1).Src(alia).Dst(first).Damage(3, -1).Build(), mt.At(2).Src(first).Dst(bram).Damage(200, -1).Landed().Build()}
				for j := range 4 {
					f.Events = append(f.Events, mt.At(int64(10+j)).Src(second).Dst(alia).Damage(1, -1).Landed().Build())
				}
				dst, want := alia, "tank"
				if other {
					dst, want = cato, "dps"
				}
				a := mt.At(20).Src(second).Dst(alia).Miss("DODGE").Sub(model.SubSwingMissed).Build()
				b := mt.At(20).Src(second).Dst(dst).Damage(1, -1).Landed().Build()
				if reverseEvents {
					a, b = b, a
				}
				f.Events = append(f.Events, a, b)
				f = tankClassFight(f)
				p := shareRuleParams(params())
				makeDetail(f, p)
				if got := collectRoleEvidence(f.Events).measured(f, p)[alia.ID]; got != want || f.Roles[alia.ID] != want {
					t.Errorf("players=%v events=%v mixed=%v: detail=%s compact=%s, want %s", reversePlayers, reverseEvents, other, f.Roles[alia.ID], got, want)
				}
			}
		}
	}
}
