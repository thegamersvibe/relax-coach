package fights

import (
	"maps"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestNightRoleEvidenceMatchesDetail(t *testing.T) {
	ward := modeltest.Pet("Invented Role Ward", alia)
	ownedNPC := modeltest.Creature("Invented Owned Role NPC", 92)
	ownedNPC.Flags = 0x40
	petTarget := modeltest.Pet("Invented Role Target", bram)
	outsider := modeltest.Player("Invented Role Visitor")
	charmed := alia
	charmed.Flags = 0x200
	friendly := bram
	friendly.Flags = 0x10
	tests := []model.Event{
		modeltest.At(1).Src(alia).Dst(giant).Damage(100, -1).Build(),
		modeltest.At(1).Src(ward).Dst(giant).Damage(200, 10).Build(),
		modeltest.At(1).Src(alia).Dst(bram).Heal(500, 20).Build(),
		modeltest.At(1).Src(ward).Dst(bram).Heal(900, 20).Build(),
		modeltest.At(1).Src(giant).Dst(bram).Absorb(ward, 1, 900).Build(),
		modeltest.At(1).Src(giant).Dst(alia).Damage(100, 10).Landed().Build(),
		modeltest.At(1).Src(giant).Dst(petTarget).Damage(900, -1).Landed().Build(),
		modeltest.At(1).Src(giant).Dst(outsider).Damage(900, -1).Landed().Build(),
		modeltest.At(1).Src(ownedNPC).Dst(bram).Damage(900, -1).Landed().Build(),
		modeltest.At(1).Src(charmed).Dst(friendly).Damage(900, -1).Build(),
		modeltest.At(1).Src(alia).Dst(giant).Damage(-900, -1).Build(),
		modeltest.At(1).Src(alia).Dst(bram).Heal(900, -20).Build(),
		{Kind: model.Damage, Stream: model.SwingSource, Src: alia, Dst: giant, Amount: model.Some(900)},
	}
	for _, boss := range []bool{false, true} {
		for _, owned := range []bool{false, true} {
			for _, e := range tests {
				f := model.Fight{Boss: boss, BossUnits: []string{giant.ID}, Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: []model.Event{
					modeltest.At(0).Src(alia).Dst(giant).Damage(100, -1).Build(),
					modeltest.At(0).Src(giant).Dst(bram).Damage(400, -1).Landed().Build(), e,
				}}
				// Project after evidence collection: ownership may be learned later.
				evidence := collectRoleEvidence(f.Events)
				if owned {
					f.Owners = map[string]string{ward.ID: alia.ID, petTarget.ID: bram.ID, ownedNPC.ID: alia.ID, giant.ID: bram.ID}
				}
				f = tankClassFight(f)
				makeDetail(f, shareRuleParams(params()))
				if got := evidence.measured(f, shareRuleParams(params())); !maps.Equal(got, f.Roles) {
					t.Fatalf("compact/detail mismatch boss=%v owned=%v kind=%v", boss, owned, e.Kind)
				}
			}
		}
	}
}

func TestNightRoleEvidenceBoundedByActors(t *testing.T) {
	es := []model.Event{}
	friendly := alia
	friendly.Flags = 0x10
	for i := 0; i < 10000; i++ {
		es = append(es, modeltest.At(int64(i)).Src(giant).Dst(friendly).Damage(100, -1).Landed().Build())
	}
	got := collectRoleEvidence(es)
	if len(got.damage) != 1 || len(got.melee) != 1 || len(got.friendlyMelee) != 1 || len(got.healing) != 0 {
		t.Fatal("compact role evidence grew with event count")
	}
	if got.melee[[2]string{giant.ID, alia.ID}] != 1000000 {
		t.Fatal("repeated melee not summed")
	}
}
