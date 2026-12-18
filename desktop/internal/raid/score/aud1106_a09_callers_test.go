package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// W3 re-combines held tank rows. Its pooled inputs and the night result
// must ignore an uncounted wipe just as they do on the ordinary path.
func TestA09HeldKillsOnly(t *testing.T) {
	c := w3Config(t)
	c.Scoring.Night.KillsOnly = true
	c.Scoring.Night.TrashShare = 0
	c.Scoring.Night.WipeWeight = 0
	c.Scoring.Night.FarmWipeWeight = 0
	c.Scoring.Night.ProgressRule = "off"
	kill, wipe := w3Pull("k", 10, 10, 2), w3Pull("w", 0, 18, 12)
	kill.Success = model.Some(1)
	wipe.Success = model.Some(0)
	x, y := w3Night(t, c, true, kill), w3Night(t, c, true, kill, wipe)
	a, b := playerScore(t, x, kill.Players[0]), playerScore(t, y, kill.Players[0])
	if !a.Tenths.Present || len(b.Fights) != 2 || a.Tenths != b.Tenths || a.Coverage != b.Coverage || a.Rank != b.Rank || a.Fights[0].Tenths != b.Fights[0].Tenths {
		t.Fatalf("kill %v vs mixed %v rows %d", a.Tenths, b.Tenths, len(b.Fights))
	}
}

// Ownership, not number of appearances in the death detail, determines
// the mechanics charge. The tail event's severity is clamped at fight end.
func TestA09DeathCharge(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps")
	p := f.Players[0]
	var deaths []model.Death
	for i, at := range []int64{f.StartMs + 10000, f.EndMs - 1, f.EndMs + 1} {
		d := model.Death{FightID: f.ID, TimeMs: at, Player: p, OwnerKind: model.OwnerPlayer, Owners: []string{p.Name}, Cause: model.CauseAvoidable}
		if i == 1 {
			d.Cause = model.CauseAfterWipe
		}
		deaths = append(deaths, d)
	}
	n := playerScore(t, score.Score([]model.Fight{f}, deaths, nil, c), p)
	m := part(t, n, "mechanics")
	if m.Evidence.Counts["owned_deaths"] != 2 || len(m.Evidence.AtMs) != 2 || m.Evidence.AtMs[1] != f.EndMs+1-f.StartMs {
		t.Fatal(m.Evidence)
	}
}
