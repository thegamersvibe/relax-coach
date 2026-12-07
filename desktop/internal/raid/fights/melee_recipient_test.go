package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestTankMeleeIncludesFriendlyRecipients(t *testing.T) {
	ownPet := modeltest.Pet("Invented Own Defender", alia)
	peerPet := modeltest.Pet("Invented Peer Defender", bram)
	guardian := modeltest.Creature("Invented Friendly Guardian", 94)
	guardian.Flags = 0x2010
	friendly := modeltest.Creature("Invented Friendly Ally", 95)
	friendly.Flags = 0x10
	visitor := modeltest.Player("Invented Friendly Visitor")
	visitor.Flags = 0x10
	for _, target := range []model.Actor{ownPet, peerPet, guardian, friendly, visitor} {
		for _, boss := range []bool{true, false} {
			for _, own := range []int64{100, 200} {
				t.Run(fmt.Sprintf("%s/boss=%v/own=%d", target.Name, boss, own), func(t *testing.T) {
					f := model.Fight{Boss: boss, BossUnits: []string{giant.ID}, Players: []model.Actor{alia, bram},
						Owners: map[string]string{ownPet.ID: alia.ID, peerPet.ID: bram.ID}, Roles: map[string]string{},
						Events: []model.Event{
							modeltest.At(0).Src(alia).Dst(giant).Damage(1, -1).Build(),
							modeltest.At(1).Src(giant).Dst(alia).Damage(own, -1).Landed().Build(),
							modeltest.At(2).Src(giant).Dst(target).Damage(1000-own, -1).Landed().Build(),
						}}
					want := "dps"
					if own == 200 {
						want = "tank"
					}
					// Collect before final ownership is applied, as in the index pass.
					evidence := collectRoleEvidence(f.Events)
					f = tankClassFight(f)
					makeDetail(f, shareRuleParams(params()))
					if f.Roles[alia.ID] != want {
						t.Errorf("detail role=%q want %q", f.Roles[alia.ID], want)
					}
					if got := evidence.measured(f, shareRuleParams(params()))[alia.ID]; got != want {
						t.Errorf("compact role=%q want %q", got, want)
					}
					if f.Roles[bram.ID] == "tank" || evidence.measured(f, shareRuleParams(params()))[bram.ID] == "tank" {
						t.Fatal("pet melee was credited to its owner")
					}
				})
			}
		}
	}
}
