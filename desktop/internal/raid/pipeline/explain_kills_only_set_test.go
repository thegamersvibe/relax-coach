package pipeline

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func killsOnlyInput(t *testing.T) ExplainInput {
	in := dpsInput(t)
	in.Config.Scoring.Night.KillsOnly = true
	in.Config.Scoring.Night.TrashShare, in.Config.Scoring.Night.WipeWeight, in.Config.Scoring.Night.FarmWipeWeight = 0, 0, 0
	in.Config.Scoring.Night.ProgressRule = "off"
	return in
}

// D3 (review S4, second opinion #5): a boss pull with an unknown outcome is
// not a kill under Kills only, and the Why names how many were not counted,
// through the public ExplainPlayer.
func TestExplainKillsOnlyUnknownOutcome(t *testing.T) {
	in := killsOnlyInput(t)
	fs := in.Night.Fights[0]
	fs.FightID = "u1"
	u := explainFight("u1", true)
	u.Success = model.Opt{}
	in.Fights["u1"] = u
	in.Night.Fights = append(in.Night.Fights, fs)
	why, _ := ExplainPlayer(in)
	want := "Kills only (officer rule): 1 boss kill counted; wipes and trash are not in this score. 1 boss pull with an unknown outcome was not counted."
	if !slices.Contains(why, want) {
		t.Fatalf("no unknown-outcome count: %q", why)
	}
}

// D2 (second opinion #6): the player's counted-death and avoidable evidence
// read the night's contributing set: under Kills only a wipe's deaths and
// hits leave his lines; the raid-wide not-engaged list is unchanged.
func TestKillsOnlyPlayerEvidenceSkipsExcludedPulls(t *testing.T) {
	c := killsOnlyInput(t).Config
	kill, wipe, trash := explainFight("k1", true), explainFight("w1", false), explainFight("t1", true)
	trash.Boss = false
	unknown := explainFight("u1", true)
	unknown.Success = model.Opt{}
	fights := []model.Fight{kill, wipe, trash, unknown}
	dropped := []model.DroppedPull{{FightID: "d1"}}
	skip := playerEvidenceSkips(model.RunRaid, fights, dropped, c)
	var ids []string
	for _, d := range skip {
		ids = append(ids, d.FightID)
	}
	if !slices.Equal(ids, []string{"d1", "w1", "t1", "u1"}) {
		t.Fatalf("skipped %v, want the dropped pull, the wipe, the trash and the unknown outcome", ids)
	}
	deaths := []DeathView{{Player: "P1", fightID: "k1"}, {Player: "P1", fightID: "w1"}}
	if got := countedDeaths(deaths, skip); len(got) != 1 || got[0].fightID != "k1" {
		t.Fatalf("counted deaths %+v", got)
	}
	if got := playerEvidenceSkips(model.RunRaid, fights, dropped, testConfig(t)); len(got) != 1 {
		t.Fatalf("mode off skips only the dropped pulls: %+v", got)
	}
}
