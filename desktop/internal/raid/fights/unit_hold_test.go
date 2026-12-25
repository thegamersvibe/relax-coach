package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The unit hold (scoring 1.10.4): on a boss pull with two or more boss or
// melee units, a player one unit swung at TankMinUnitHoldSwings (5) straight
// times is a tank whatever his share of the pull's melee. Both role paths
// (the detailed fight and the compact night vote) must agree.
func TestTankUnitHoldBothPaths(t *testing.T) {
	second := modeltest.Creature("Invented Storm Keeper", 82)
	second.Flags = 0x40
	pet := modeltest.Pet("Invented Defender", cato)
	silent := modeltest.Creature("Invented Quiet Keeper", 83)
	landed := func(ms int64, src, dst model.Actor) model.Event {
		return modeltest.At(ms).Src(src).Dst(dst).Damage(1, -1).Landed().Build()
	}
	missed := func(ms int64, src, dst model.Actor) model.Event {
		return modeltest.At(ms).Src(src).Dst(dst).Miss("PARRY").Sub(model.SubSwingMissed).Build()
	}
	straight := func(n int) []model.Event {
		var es []model.Event
		for i := range n {
			es = append(es, landed(int64(100+i), second, alia))
		}
		return es
	}
	for _, tc := range []struct {
		name        string
		swings      []model.Event
		boss, melee []string
		want        string
	}{
		{"five straight", straight(5), []string{giant.ID, second.ID}, nil, "tank"},
		{"four straight", straight(4), []string{giant.ID, second.ID}, nil, "dps"},
		{"a parried swing counts", append(straight(4), missed(110, second, alia)), []string{giant.ID, second.ID}, nil, "tank"},
		{"a swing at another player breaks the run", append(append(straight(3), landed(105, second, cato)), landed(106, second, alia), landed(107, second, alia)), []string{giant.ID, second.ID}, nil, "dps"},
		{"a swing at a pet does not", append(append(straight(3), landed(105, second, pet)), landed(106, second, alia), landed(107, second, alia)), []string{giant.ID, second.ID}, nil, "tank"},
		{"another unit's swing does not", append(append(straight(3), landed(105, giant, cato)), landed(106, second, alia), landed(107, second, alia)), []string{giant.ID, second.ID}, nil, "tank"},
		{"a melee unit counts", straight(5), []string{giant.ID}, []string{second.ID}, "tank"},
		{"one unit: the share decides", straight(5), []string{second.ID}, nil, "dps"},
		{"not a boss or melee unit", straight(5), []string{giant.ID, silent.ID}, nil, "dps"},
		{"an earlier run counts", append(append(straight(5), landed(105, second, cato)), landed(106, second, alia)), []string{giant.ID, second.ID}, nil, "tank"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []model.Event{modeltest.At(1).Src(alia).Dst(giant).Damage(10, -1).Build()}
			for i := range 40 { // the pull's melee: alia's runs stay far under the 20% share
				events = append(events, landed(int64(10+i), giant, bram), landed(int64(60+i), second, bram))
			}
			events = append(events, tc.swings...)
			f := model.Fight{Boss: true, BossUnits: tc.boss, MeleeUnits: tc.melee, Players: []model.Actor{alia, bram, cato}, Owners: map[string]string{pet.ID: cato.ID}, Roles: map[string]string{}, Events: events}
			f = tankClassFight(f)
			if got := collectRoleEvidence(f.Events).measured(f, shareRuleParams(params()))[alia.ID]; got != tc.want {
				t.Errorf("compact vote=%q want %q", got, tc.want)
			}
			makeDetail(f, shareRuleParams(params()))
			if f.Roles[alia.ID] != tc.want {
				t.Errorf("detail role=%q want %q", f.Roles[alia.ID], tc.want)
			}
		})
	}
}

func TestTankUnitHoldNotOnTrash(t *testing.T) {
	second := modeltest.Creature("Invented Storm Keeper", 82)
	second.Flags = 0x40
	events := []model.Event{modeltest.At(1).Src(alia).Dst(giant).Damage(10, -1).Build()}
	for i := range 40 {
		events = append(events, modeltest.At(int64(10+i)).Src(giant).Dst(bram).Damage(1, -1).Landed().Build())
	}
	for i := range 6 {
		events = append(events, modeltest.At(int64(100+i)).Src(second).Dst(alia).Damage(1, -1).Landed().Build())
	}
	f := model.Fight{BossUnits: []string{giant.ID, second.ID}, Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: events}
	f = tankClassFight(f)
	if got := collectRoleEvidence(f.Events).measured(f, shareRuleParams(params()))[alia.ID]; got != "dps" {
		t.Errorf("compact vote=%q want dps", got)
	}
}
