package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// T3 round 2 (owner decision, kept): on a 3489 pull the player who holds the
// melee unit 271308 is a tank, and a tank is not a dps peer. The dps rows
// compare without him: two dps give 2 peers and a provisional Output (the
// minimum is 3), and a lone dps has no peer, so his Output does not apply.
// The pipeline test TestBarrow3489HeldNightMovesTheDpsRows pins the same
// rows end to end from a log.
func TestHeld3489MeleeUnitTankIsNoDpsPeer(t *testing.T) {
	c := config(t)
	held := func(roles ...string) model.Fight {
		f := fixture(roles...)
		f.EncounterID = 3489
		f.MeleeUnits = []string{mt.Creature("Synthetic Claw", 271308).ID}
		return f
	}
	output := func(t *testing.T, f model.Fight, id string) model.Part {
		t.Helper()
		for _, n := range score.Score([]model.Fight{f}, nil, nil, c) {
			if n.PlayerID == id {
				return part(t, n, "output")
			}
		}
		t.Fatalf("no row for %s", id)
		return model.Part{}
	}
	t.Run("two dps: 2 peers, provisional", func(t *testing.T) {
		f := held("tank", "dps", "dps")
		for _, p := range f.Players[1:] {
			got := output(t, f, p.ID)
			if !got.Tenths.Present || got.Evidence.Counts["baseline_players"] != 2 || !got.Provisional {
				t.Errorf("%s output %+v, want measured with 2 peers, provisional", p.Name, got)
			}
		}
	})
	t.Run("one dps: no peer, output not applicable", func(t *testing.T) {
		f := held("tank", "dps")
		got := output(t, f, f.Players[1].ID)
		if got.Tenths.Present || got.Evidence.Counts[score.NoRolePeer] != 1 {
			t.Fatalf("lone dps output %+v, want not applicable (%s = 1)", got, score.NoRolePeer)
		}
	})
}
