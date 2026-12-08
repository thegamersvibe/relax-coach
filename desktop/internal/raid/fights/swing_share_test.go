package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A non-raid run keeps the landed-swing rule. Bram takes 3 of 16 landed swings
// (18.75%) and 3 of the top taker's 5: a tank at the 0.15 share, not at 0.20.
// The four others take 2 of 16 (12.5%) each and stay below the share.
func TestTrashSwingShareBetweenFifteenAndTwentyPercentIsTank(t *testing.T) {
	others := []model.Actor{groupPlayer("Dara-PvP-EU"), groupPlayer("Edda-PvP-EU"), groupPlayer("Finn-PvP-EU"), groupPlayer("Gwen-PvP-EU")}
	es := []model.Event{{TimeMs: 0}}
	at := int64(20000)
	hit := func(dst model.Actor, n int) {
		for range n {
			es = append(es, modeltest.At(at).Src(giant).Dst(dst).Damage(10, -1).Landed().Build())
			at++
		}
	}
	hit(alia, 5)
	hit(bram, 3)
	for _, o := range others {
		hit(o, 2)
	}
	f := only(t, build(t, es, params())).Fights[0]
	if f.Boss || f.Roles[alia.ID] != "tank" || f.Roles[bram.ID] != "tank" {
		t.Fatalf("roles alia %q bram %q, want tank and tank (bram holds 18.75%% of landed swings; the share is 0.15)", f.Roles[alia.ID], f.Roles[bram.ID])
	}
	for _, o := range others {
		if f.Roles[o.ID] == "tank" {
			t.Fatalf("%s holds 12.5%% of landed swings and is tank; the share is 0.15", o.Name)
		}
	}
}
