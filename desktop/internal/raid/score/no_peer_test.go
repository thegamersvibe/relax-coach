package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// noPeerMarker is the evidence count on a role-relative part that is not
// applicable on a pull: no same-role peer to compare with (1.9.11 C2).
const noPeerMarker = "no_role_peer"

func fightOf(t *testing.T, kind model.RunKind, f model.Fight, i int, c cfg.Config) model.FightScore {
	t.Helper()
	n := score.NewNight(kind, []model.Fight{f}, nil, c)
	n.Fight(f, nil)
	return playerScore(t, n.Result(), f.Players[i]).Fights[0]
}

func partOf(t *testing.T, fs model.FightScore, name string) model.Part {
	t.Helper()
	for _, p := range fs.Parts {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("missing part %s", name)
	return model.Part{}
}

// tankRelativeConfig keeps the shipped tank weights for output (10),
// activity (20) and mechanics (35) and drops preparation and utility, so
// the coverage arithmetic is in the comments.
func tankRelativeConfig(t *testing.T) cfg.Config {
	c := config(t)
	c.Scoring.Weights.Tank = cfg.PartWeights{Output: 10, Activity: 20, Mechanics: 35}
	return c
}

// C2 (1.9.11, test 27): a lone tank's output and activity are not
// applicable on the pull: they leave the coverage denominator (not a 0, not
// missing). Mechanics (deaths only, 50/80 after C1) is 35*.625 = 21.875 of
// the 35 left: coverage 62. With one tank peer both parts count as today,
// Provisional below min_baseline_players (2 < 3): (10+20+21.875)/65 = 79.
func TestCoverage_NoPeerRoleRelativePartsNA(t *testing.T) {
	c := tankRelativeConfig(t)
	lone := fightOf(t, model.RunRaid, fixture("tank", "dps", "dps"), 0, c)
	for _, name := range []string{"output", "activity"} {
		p := partOf(t, lone, name)
		if p.Tenths.Present || p.NotBuilt || p.Evidence.Counts[noPeerMarker] != 1 {
			t.Fatalf("lone tank %s: %+v", name, p)
		}
	}
	if lone.Coverage != 62 || lone.Tenths != model.Some(1000) {
		t.Fatalf("lone tank fight: coverage=%d tenths=%v, want 62/1000", lone.Coverage, lone.Tenths)
	}

	peer := fightOf(t, model.RunRaid, fixture("tank", "tank", "dps", "dps"), 0, c)
	for _, name := range []string{"output", "activity"} {
		p := partOf(t, peer, name)
		if !p.Tenths.Present || !p.Provisional || p.Coverage != 100 {
			t.Fatalf("tank with a peer %s: %+v", name, p)
		}
		if _, ok := p.Evidence.Counts[noPeerMarker]; ok {
			t.Fatalf("tank with a peer %s carries %s", name, noPeerMarker)
		}
	}
	if peer.Coverage != 79 {
		t.Fatalf("tank with a peer: coverage=%d, want 79", peer.Coverage)
	}

	// A dungeon run keeps its rules (C1 and C2 are raid only): the lone
	// tank's parts stay missing (35*.5/65 = 26), with no marker.
	d := fightOf(t, model.RunDungeon, fixture("tank", "dps", "dps"), 0, c)
	if d.Coverage != 26 || partOf(t, d, "output").Evidence.Counts[noPeerMarker] != 0 {
		t.Fatalf("dungeon lone tank: coverage=%d output=%+v", d.Coverage, partOf(t, d, "output"))
	}
}

// C2 (test 28): a pull with one healer gets the same rule. Activity is
// role-relative and leaves the denominator; healer output keeps its team
// measure (unhealed deaths, not peer-relative) and only the individual
// measure (low-health healing against the other healers) leaves: output is
// the team score at full coverage over half its weight (12.5).
// Coverage: (12.5 + 20*.70) / (12.5 + 20) = 26.5/32.5 = 81.
func TestCoverage_LoneHealerSameRule(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.Healer = cfg.PartWeights{Output: 25, Activity: 25, Mechanics: 20}
	f := fixture("tank", "tank", "healer", "dps", "dps")
	lone := fightOf(t, model.RunRaid, f, 2, c)
	act := partOf(t, lone, "activity")
	if act.Tenths.Present || act.Evidence.Counts[noPeerMarker] != 1 {
		t.Fatalf("lone healer activity: %+v", act)
	}
	out := partOf(t, lone, "output")
	if out.Tenths != model.Some(1000) || out.Coverage != 100 || out.Evidence.Counts[noPeerMarker] != 0 {
		t.Fatalf("lone healer output: %+v", out)
	}
	if lone.Coverage != 81 || lone.UnrankedReason != "" {
		t.Fatalf("lone healer fight: coverage=%d reason=%q, want 81", lone.Coverage, lone.UnrankedReason)
	}

	// Two healers: as today, no marker on either part.
	two := fightOf(t, model.RunRaid, fixture("tank", "tank", "healer", "healer", "dps"), 2, c)
	for _, name := range []string{"output", "activity"} {
		if _, ok := partOf(t, two, name).Evidence.Counts[noPeerMarker]; ok {
			t.Fatalf("healer with a peer %s carries %s", name, noPeerMarker)
		}
	}
}

// C2 (test 30): the two-tank night minus D. T is alone on every boss pull
// with perfect mechanics; before C1+C2 his coverage is 35*.80/65 = 43 at
// most, now 100: he reaches the 0.60 minimum and his only unranked reason
// is R3's "no second tank".
func TestLoneTankRanks(t *testing.T) {
	c := tankRelativeConfig(t)
	c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 80, "boss_swings": 20}
	fights := twoTankNight(0, 11)
	got := score.Score(fights, nil, nil, c)
	tank := playerScore(t, got, fights[0].Players[0])
	if tank.Coverage < 60 || tank.UnrankedReason != model.ReasonLoneTank || tank.Tenths != model.Some(1000) {
		t.Fatalf("lone T: coverage=%d tenths=%v reason=%q", tank.Coverage, tank.Tenths, tank.UnrankedReason)
	}
	checkStream(t, model.RunRaid, fights, c)
}

// C2 v4 (test 31): an outside baseline cell for the boss, the lone tank's
// spec and the dps metric (n=15, median > 0) makes his output applicable on
// a kill: scored against the cell, counted in coverage, no marker; activity
// stays not applicable. On a wipe, and with the cell at n=14 or median 0,
// output is not applicable again.
func TestCoverage_OutsideCellMakesOutputApplicable(t *testing.T) {
	protection := "WARRIOR.protection"
	lone := func(kill bool, edit func(*cfg.Config)) model.FightScore {
		c := foreverConfig(t)
		c.Forever.Cells[0].Profile = &protection
		c.Forever.Cells[0].Class, c.Forever.Cells[0].Spec = "WARRIOR", "Protection"
		if edit != nil {
			edit(&c)
		}
		f := fixture("tank", "dps", "dps")
		f.EncounterID = 3062
		f.Specs = map[string]string{f.Players[0].ID: protection}
		if !kill {
			f.Success = model.Some(0)
		}
		return fightOf(t, model.RunRaid, f, 0, c)
	}
	kill := lone(true, nil)
	out := partOf(t, kill, "output")
	if !out.Tenths.Present || out.Baseline != "external:forever-logs:2026-01-02" || out.Evidence.Counts[noPeerMarker] != 0 {
		t.Fatalf("kill output against the cell: %+v", out)
	}
	if act := partOf(t, kill, "activity"); act.Tenths.Present || act.Evidence.Counts[noPeerMarker] != 1 {
		t.Fatalf("kill activity: %+v", act)
	}
	for name, fs := range map[string]model.FightScore{
		"wipe":        lone(false, nil),
		"14 entries":  lone(true, func(c *cfg.Config) { c.Forever.Cells[0].Entries = 14 }),
		"zero median": lone(true, func(c *cfg.Config) { c.Forever.Cells[0].Median = 0 }),
	} {
		if out := partOf(t, fs, "output"); out.Tenths.Present || out.Evidence.Counts[noPeerMarker] != 1 {
			t.Fatalf("%s: output %+v, want not applicable", name, out)
		}
	}
}
