package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestNightRoleEvidenceFilters(t *testing.T) {
	otherBoss := modeltest.Creature("Invented Other Enemy", 96)
	otherBoss.Flags = 0x40
	visitor := modeltest.Player("Invented Unproved Recipient")
	petSource, friendlySource := giant, giant
	petSource.Flags, friendlySource.Flags = 0x2040, 0x10
	for _, tc := range []struct {
		name  string
		event model.Event
		want  string
	}{
		{"boss units", modeltest.At(3).Src(otherBoss).Dst(bram).Damage(900, -1).Landed().Build(), "tank"},
		{"nonparticipant target", modeltest.At(3).Src(giant).Dst(visitor).Damage(900, -1).Landed().Build(), "tank"},
		{"pet source", modeltest.At(3).Src(petSource).Dst(bram).Damage(900, -1).Landed().Build(), "tank"},
		{"hostile reaction", modeltest.At(3).Src(friendlySource).Dst(bram).Damage(900, -1).Landed().Build(), "tank"},
		{"landed swing", modeltest.At(3).Src(giant).Dst(bram).Damage(900, -1).Build(), "tank"},
		{"eligible control", modeltest.At(3).Src(giant).Dst(bram).Damage(900, -1).Landed().Build(), "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := model.Fight{Boss: true, BossUnits: []string{giant.ID}, Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: []model.Event{
				modeltest.At(0).Src(alia).Dst(giant).Damage(1, -1).Build(),
				modeltest.At(1).Src(giant).Dst(alia).Damage(50, -1).Landed().Build(),
				modeltest.At(2).Src(giant).Dst(bram).Damage(50, -1).Landed().Build(), tc.event,
			}}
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

func TestTrashNightRoleRequiresMeasuredRole(t *testing.T) {
	for _, night := range []string{"dps", "healer", "tank"} {
		f := model.Fight{Players: []model.Actor{alia}, Roles: map[string]string{}}
		applyTrashNightRole(f, &Run{Kind: model.RunRaid, nightRoles: map[string]string{alia.ID: night}}, params())
		if f.Roles[alia.ID] != "" {
			t.Errorf("empty measured role became %q", f.Roles[alia.ID])
		}
		f.Roles[alia.ID] = "dps"
		applyTrashNightRole(f, &Run{Kind: model.RunRaid, nightRoles: map[string]string{alia.ID: night}}, params())
		if f.Roles[alia.ID] != night {
			t.Errorf("measured dps did not inherit %q", night)
		}
	}
}

func TestNightRoleFriendlyEvidenceIsEventLocal(t *testing.T) {
	visitor := modeltest.Player("Invented Changing Recipient")
	friendly := visitor
	friendly.Flags = 0x10
	f := model.Fight{Boss: true, BossUnits: []string{giant.ID}, Players: []model.Actor{alia}, Roles: map[string]string{}, Events: []model.Event{
		modeltest.At(0).Src(giant).Dst(alia).Damage(20, -1).Landed().Build(),
		modeltest.At(1).Src(giant).Dst(friendly).Damage(80, -1).Landed().Build(),
		modeltest.At(2).Src(giant).Dst(visitor).Damage(900, -1).Landed().Build(),
	}}
	f = tankClassFight(f)
	if got := collectRoleEvidence(f.Events).measured(f, shareRuleParams(params()))[alia.ID]; got != "tank" {
		t.Errorf("compact vote=%q", got)
	}
	makeDetail(f, shareRuleParams(params()))
	if f.Roles[alia.ID] != "tank" {
		t.Errorf("detail role=%q", f.Roles[alia.ID])
	}
}
