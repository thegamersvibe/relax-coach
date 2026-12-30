package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestOutsiderHitCannotChangeBossUnitsOrRoles(t *testing.T) {
	// No unit has the encounter's name: health decides.
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: "Invented council", InstanceID: model.Some(43), GroupSize: 10, Success: model.Some(1), FightMs: model.Some(10000)}, 1000, 11000)
	hit := modeltest.At(1001).Src(alia).Dst(giant).Damage(100, -1).Build()
	hit.InfoUnit, hit.HPMax = giant.ID, model.Some(1000)
	base := []model.Event{start, hit,
		modeltest.At(1002).Src(giant).Dst(alia).Damage(10, -1).Landed().Build(),
		modeltest.At(1003).Src(bram).Dst(giant).Damage(100, -1).Build(),
		modeltest.At(1004).Src(cato).Dst(alia).Heal(100, 0).Build(),
	}
	clean := only(t, build(t, append(append([]model.Event{}, base...), end), shareRuleParams(params()))).Fights[0]
	if !reflect.DeepEqual(clean.BossUnits, []string{giant.ID}) || clean.Roles[alia.ID] != "tank" || clean.Roles[bram.ID] != "dps" || clean.Roles[cato.ID] != "healer" {
		t.Fatal("control did not establish boss and roles", clean.BossUnits, clean.Roles)
	}
	outside := modeltest.Player("InventedBossVisitor-Example")
	outside.Flags = 0x518
	decoy := modeltest.Creature("Invented Unrelated Giant", 999)
	for _, source := range []model.Actor{outside, modeltest.Pet("InventedOutsidePet", outside)} {
		extra := modeltest.At(1005).Src(source).Dst(decoy).Damage(1, -1).Build()
		extra.InfoUnit, extra.HPMax = decoy.ID, model.Some(1000000)
		events := append(append([]model.Event{}, base...), extra, end)
		for _, detailed := range []bool{false, true} {
			p := shareRuleParams(params())
			if !detailed {
				p.DetailsFor = nil
			}
			built := build(t, events, p)
			got := only(t, built).Fights[0]
			if !reflect.DeepEqual(got.BossUnits, clean.BossUnits) || detailed && !reflect.DeepEqual(got.Roles, clean.Roles) {
				t.Fatalf("outsider hit changed selection: detail=%v bosses=%v roles=%v", detailed, got.BossUnits, got.Roles)
			}
			if detailed {
				if msg := streamParity(events, p, deepCopy(built), nil); msg != "" {
					t.Fatal(msg)
				}
			}
		}
	}
}
