package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.11 R2 with B2: the dps peer set that drops an off-tank from the median
// is the same set C2 asks for a peer. A dps whose only other dps on the pull
// is an off-tank has no one to compare with: his unmeasured output is not
// applicable (no_role_peer), not missing, exactly as on a pull without the
// off-tank.
func TestOffTank_OnlyDpsPeerOffTankIsNoRolePeer(t *testing.T) {
	c := config(t)
	f := fixture("tank", "dps", "dps")
	markOffTank(t, &f, f.Players[1].ID)
	out := partOf(t, fightOf(t, model.RunRaid, f, 2, c), "output")
	if out.Tenths.Present || out.Evidence.Counts[score.NoRolePeer] != 1 {
		t.Fatalf("output tenths=%v %s=%d, want not applicable with %s=1 (the off-tank is no dps peer)",
			out.Tenths, score.NoRolePeer, out.Evidence.Counts[score.NoRolePeer], score.NoRolePeer)
	}
}
