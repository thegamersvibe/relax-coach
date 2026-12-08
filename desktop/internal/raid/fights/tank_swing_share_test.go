package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A dungeon run keeps the landed-swing tank rule, whose share bound is
// inclusive: of 100 landed boss swings {30, 15, 15, 15, 15, 10}, each 15 is
// exactly TankMinBossSwingShare (15%) and exactly half of the top taker's 30
// (TankMinTopRatio), so five players are tanks and the 10% player is not.
// (On a raid run the same counts give one tank by the melee-damage share.)
func TestTankLandedSwingShareBoundaryDungeon(t *testing.T) {
	es, players := tankFight([]int{30, 15, 15, 15, 15, 10})
	for i, e := range es {
		if e.Enc != nil {
			enc := *e.Enc
			enc.InstanceID = model.Some(42) // the listed dungeon in params()
			es[i].Enc = &enc
		}
	}
	run := only(t, build(t, es, params()))
	if run.Kind != model.RunDungeon {
		t.Fatalf("kind=%v, want dungeon", run.Kind)
	}
	f := run.Fights[0]
	for i, a := range players {
		want := "tank"
		if i == len(players)-1 {
			want = "" // no output evidence and below the share
		}
		if f.Roles[a.ID] != want {
			t.Errorf("player %d: role=%q want %q (roles %v)", i, f.Roles[a.ID], want, f.Roles)
		}
	}
}
