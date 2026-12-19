package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"testing"
)

func TestA07FullAbsorbCannotCompleteHold(t *testing.T) {
	other := mt.Creature("Beryl Sentry", 89)
	other.Flags = 0x40
	first := giant
	first.Flags = 0x40
	f := model.Fight{Boss: true, Players: []model.Actor{alia, bram}, BossUnits: []string{first.ID, other.ID}, Roles: map[string]string{}}
	f.Events = []model.Event{mt.At(1).Src(alia).Dst(first).Damage(10, -1).Build(), mt.At(2).Src(first).Dst(bram).Damage(100, -1).Landed().Build()}
	for j := range 3 {
		f.Events = append(f.Events, mt.At(int64(10+j)).Src(other).Dst(alia).Damage(1, -1).Landed().Build())
	}
	m := mt.At(20).Src(other).Dst(alia).Miss("ABSORB").Sub(model.SubSwingMissed).Build()
	h := mt.At(21).Src(other).Dst(alia).Damage(0, -1).Landed().Build()
	m.Absorbed, h.Absorbed = model.Some(10), model.Some(10)
	f.Events = append(f.Events, m, h)
	f = tankClassFight(f)
	p := shareRuleParams(params())
	makeDetail(f, p)
	if got := collectRoleEvidence(f.Events).measured(f, p)[alia.ID]; got != "dps" || f.Roles[alia.ID] != "dps" {
		t.Fatalf("four rolls: compact=%v detail=%v", got, f.Roles[alia.ID])
	}
}
