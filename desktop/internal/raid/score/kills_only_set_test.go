package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D2 (review S1, second opinion #1 and #6): under Kills only one
// contributing-set filter feeds every walk: the night-role election, the page
// summary, tank eligibility, W3 survival pooling and the night Baseline.

func wipeOf(f model.Fight, id string) model.Fight {
	f.ID, f.Success = id, model.Some(0)
	return f
}

// A dps kill plus two boss wipes he healed: the wipes must not elect the
// healer role; the night is the kill's dps score.
func TestKillsOnlyWipesDoNotElectRole(t *testing.T) {
	c := killsOnlyConfig(t)
	kill := fixture("dps", "dps")
	w1, w2 := wipeOf(fixture("healer", "dps"), "boss-wipe-1"), wipeOf(fixture("healer", "dps"), "boss-wipe-2")
	p := kill.Players[0]
	ref := playerScore(t, score.Score([]model.Fight{kill}, nil, nil, c), p)
	fights := []model.Fight{w1, kill, w2}
	n := playerScore(t, score.Score(fights, nil, nil, c), p)
	if !ref.Tenths.Present || n.Tenths != ref.Tenths || n.UnrankedReason != ref.UnrankedReason {
		t.Fatalf("night %v %q, want the kill's dps %v %q", n.Tenths, n.UnrankedReason, ref.Tenths, ref.UnrankedReason)
	}
	sum, err := score.NightRoleParts(model.RunRaid, fights, n, c)
	if err != nil || sum.Role != "dps" || sum.Split {
		t.Fatalf("page summary role %q split %v err %v, want dps", sum.Role, sum.Split, err)
	}
}

// A boss-role tie (one dps kill, one healer kill) is not broken by trash
// under Kills only: trash is outside the night.
func TestKillsOnlyTrashDoesNotBreakTie(t *testing.T) {
	c := killsOnlyConfig(t)
	k1 := fixture("dps", "dps")
	k1.ID = "kill-1"
	k2 := fixture("healer", "dps")
	k2.ID = "kill-2"
	trash := fixture("healer", "dps")
	trash.ID, trash.Boss = "trash-pull", false
	fights := []model.Fight{k1, k2, trash}
	p := k1.Players[0]
	n := playerScore(t, score.Score(fights, nil, nil, c), p)
	if n.UnrankedReason != model.ReasonRoleVaries {
		t.Fatalf("reason %q, want %q (trash broke the tie)", n.UnrankedReason, model.ReasonRoleVaries)
	}
	if sum, _ := score.NightRoleParts(model.RunRaid, fights, n, c); !sum.Split {
		t.Fatalf("page summary role %q, want split", sum.Role)
	}
}

// A second tank seen only on an excluded wipe does not lift the lone-tank
// label.
func TestKillsOnlyWipeTankIsNotASecondTank(t *testing.T) {
	c := tankMechanicsConfig(t)
	c.Scoring.Night = killsOnlyConfig(t).Scoring.Night
	kill := fixture("tank", "dps", "dps")
	wipe := wipeOf(fixture("tank", "tank", "dps"), "boss-wipe")
	p := kill.Players[0]
	alone := playerScore(t, score.Score([]model.Fight{kill}, nil, nil, c), p)
	n := playerScore(t, score.Score([]model.Fight{kill, wipe}, nil, nil, c), p)
	if alone.UnrankedReason != model.ReasonLoneTank || n.UnrankedReason != alone.UnrankedReason {
		t.Fatalf("reason %q, kill alone %q", n.UnrankedReason, alone.UnrankedReason)
	}
}

// W3: an excluded wipe's boss melee does not join the tank's survival pool.
func TestKillsOnlyWipeMeleeNotPooled(t *testing.T) {
	c := w3Config(t)
	c.Scoring.Night = killsOnlyConfig(t).Scoring.Night
	kill := w3Pull("kill", 10, 10, 2)
	wipe := wipeOf(w3Pull("wipe", 0, 20, 20), "wipe")
	p := kill.Players[0]
	alone := w3Mechanics(t, w3Night(t, c, true, kill), p, 0)
	both := w3Mechanics(t, w3Night(t, c, true, kill, wipe), p, 0)
	if both.Tenths != alone.Tenths || both.Evidence.Counts["points_tenths.boss_avoided"] != alone.Evidence.Counts["points_tenths.boss_avoided"] {
		t.Fatalf("kill mechanics %v %v, kill alone %v %v", both.Tenths, both.Evidence.Counts, alone.Tenths, alone.Evidence.Counts)
	}
}

// The night Baseline comes from contributing rows only.
func TestKillsOnlyBaselineFromCountedRows(t *testing.T) {
	c := killsOnlyConfig(t)
	kill := fixture("dps")
	wipe := wipeOf(fixture("dps", "dps"), "boss-wipe")
	p := kill.Players[0]
	alone := playerScore(t, score.Score([]model.Fight{kill}, nil, nil, c), p)
	n := playerScore(t, score.Score([]model.Fight{kill, wipe}, nil, nil, c), p)
	if mix := playerScore(t, score.Score([]model.Fight{kill, wipe}, nil, nil, config(t)), p); mix.Baseline == alone.Baseline {
		t.Fatalf("fixture: the wipe must carry another baseline (%q)", mix.Baseline)
	}
	if n.Baseline != alone.Baseline {
		t.Fatalf("baseline %q, kill alone %q", n.Baseline, alone.Baseline)
	}
}

// D3 (review S4, second opinion #5): a boss pull with an unknown outcome is
// not a confirmed kill: with no confirmed kill left, ReasonNoKills.
func TestKillsOnlyUnknownOutcomeIsNotAKill(t *testing.T) {
	c := killsOnlyConfig(t)
	f := fixture("dps", "dps")
	f.Success = model.Opt{}
	if score.Counts(model.RunRaid, f, c) {
		t.Fatal("an unknown outcome counted as a kill")
	}
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
	if n.Tenths.Present || n.UnrankedReason != model.ReasonNoKills {
		t.Fatalf("unknown outcome: %v %q, want no score and %q", n.Tenths, n.UnrankedReason, model.ReasonNoKills)
	}
	if !score.Counts(model.RunRaid, f, config(t)) {
		t.Fatal("mode off counts every row")
	}
}
