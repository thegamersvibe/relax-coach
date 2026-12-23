package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// healerSwitchNight: boss kills of the same length (weight 1 each) where
// player 0 heals every pull, player 1 (S) is dps on the first sDps and
// switches to healer on the remaining sHeal, and players 2 and 3 are dps.
func healerSwitchNight(sDps, sHeal int) []model.Fight {
	var out []model.Fight
	for i := 0; i < sDps+sHeal; i++ {
		s := "dps"
		if i >= sDps {
			s = "healer"
		}
		f := fixture("healer", s, "dps", "dps")
		f.ID, f.Boss = fmt.Sprintf("healer-switch-%02d", i), true
		out = append(out, f)
	}
	return out
}

// Healer pulls score mechanics only (no death: 100); dps pulls output only
// (all dps deal the same damage: 70).
func healerMechanicsConfig(t *testing.T) cfg.Config {
	c := tankMechanicsConfig(t)
	c.Scoring.Weights.Healer = cfg.PartWeights{Mechanics: 100}
	c.Scoring.CoreParts["healer"] = []string{"mechanics"}
	return c
}

// Scoring 1.10.4: a raid boss pull a player healed counts in his night
// whatever his night role, at the healer weights, like a boss pull he tanked
// (1.9.11 R1). S is dps on 7 pulls (70) and healer on 3 (100): his night is
// (7*70 + 3*100)/10 = 79.0, not the dps-only 70.0.
func TestNightRole_HealerPullsCountForDpsNightRole(t *testing.T) {
	c := healerMechanicsConfig(t)
	fights := healerSwitchNight(7, 3)
	got := score.Score(fights, nil, nil, c)
	s := playerScore(t, got, fights[0].Players[1])
	if s.Tenths != model.Some(790) || s.Coverage != 100 || s.UnrankedReason != "" {
		t.Fatalf("S: tenths=%v coverage=%d reason=%q, want 790/100/\"\"", s.Tenths, s.Coverage, s.UnrankedReason)
	}
	weights, _ := score.NightContributing(model.RunRaid, fights, s, "dps", c)
	if len(weights) != 10 {
		t.Fatalf("S's contributing pulls = %d, want 10 (7 dps + 3 healer)", len(weights))
	}
	sum, err := score.NightRoleParts(model.RunRaid, fights, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Role != "dps" || sum.Split || sum.Parts["mechanics"] == nil || sum.Parts["output"] == nil {
		t.Fatalf("S's night: role=%q split=%v parts=%v, want dps with the healer pulls' mechanics", sum.Role, sum.Split, sum.Parts)
	}
	checkStream(t, model.RunRaid, fights, c)
}

// The same holds for a tank night: his healer boss pull counts.
func TestNightRole_HealerPullCountsForTankNightRole(t *testing.T) {
	c := healerMechanicsConfig(t)
	var fights []model.Fight
	for i, role := range []string{"tank", "tank", "healer"} {
		f := fixture("tank", role, "dps")
		f.ID, f.Boss = fmt.Sprintf("healer-switch-tank-%d", i), true
		fights = append(fights, f)
	}
	got := score.Score(fights, nil, nil, c)
	s := playerScore(t, got, fights[0].Players[1])
	if weights, _ := score.NightContributing(model.RunRaid, fights, s, "tank", c); len(weights) != 3 {
		t.Fatalf("tank-night contributing pulls = %d, want 3", len(weights))
	}
	checkStream(t, model.RunRaid, fights, c)
}

// The rule is for boss pulls of a raid: a healer trash pull and a dungeon
// healer pull stay out of a dps night (70.0).
func TestNightRole_HealerSwitchOnlyRaidBoss(t *testing.T) {
	c := healerMechanicsConfig(t)
	fights := healerSwitchNight(7, 3)
	for i := 7; i < 10; i++ {
		fights[i].Boss = false
	}
	s := playerScore(t, score.Score(fights, nil, nil, c), fights[0].Players[1])
	if weights, _ := score.NightContributing(model.RunRaid, fights, s, "dps", c); len(weights) != 7 {
		t.Fatalf("healer trash pulls counted: %d contributing, want 7", len(weights))
	}
	fights = healerSwitchNight(7, 3)
	n := score.NewNight(model.RunDungeon, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	s = playerScore(t, n.Result(), fights[0].Players[1])
	if s.Tenths != model.Some(700) {
		t.Fatalf("dungeon S: tenths=%v, want 700", s.Tenths)
	}
}

// A healer night counts each healer pull once: player 0 heals three boss
// kills (one with an owned death, so its mechanics is lower) and tanks a
// fourth (R1). All weigh the same, so the night is the plain mean of the four
// rows; counting the healer rows twice would move it by more than a tenth.
func TestNightRole_HealerNightCountsHealerPullsOnce(t *testing.T) {
	c := healerMechanicsConfig(t)
	var fights []model.Fight
	for i, role := range []string{"healer", "healer", "healer", "tank"} {
		f := fixture(role, "tank", "dps")
		if role == "tank" {
			f = fixture(role, "dps", "dps")
		}
		f.ID, f.Boss = fmt.Sprintf("healer-night-%d", i), true
		fights = append(fights, f)
	}
	p := fights[0].Players[0]
	deaths := []model.Death{mt.DeathOf(p, fights[0].ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
	h := playerScore(t, score.Score(fights, deaths, nil, c), p)
	if len(h.Fights) != 4 {
		t.Fatalf("healer rows=%d", len(h.Fights))
	}
	sum, low := int64(0), int64(1000)
	for _, fs := range h.Fights {
		sum += fs.Tenths.V
		low = min(low, fs.Tenths.V)
	}
	if low > 900 || !h.Tenths.Present || h.Tenths.V*4 < sum-4 || h.Tenths.V*4 > sum+4 {
		t.Fatalf("healer night tenths=%v, want the mean of %d/4 (lowest row %d)", h.Tenths, sum, low)
	}
}

// A healer night is unchanged: player 0 heals all ten pulls (100.0).
func TestNightRole_HealerNightUnchanged(t *testing.T) {
	c := healerMechanicsConfig(t)
	fights := healerSwitchNight(7, 3)
	h := playerScore(t, score.Score(fights, nil, nil, c), fights[0].Players[0])
	if h.Tenths != model.Some(1000) || len(h.Fights) != 10 {
		t.Fatalf("healer: tenths=%v fights=%d", h.Tenths, len(h.Fights))
	}
}

// A tank night's healer boss pull counts at its healer score: S tanks two
// boss kills (rows 70.0 with an owned death and 100.0) and heals a third
// (100.0). All weigh the same, so his tank night is (70 + 100 + 100) / 3 =
// 90.0 at full coverage; without the healer pull it would be 85.0.
func TestNightRole_HealerPullScoresInTankNight(t *testing.T) {
	c := healerMechanicsConfig(t)
	var fights []model.Fight
	for i, role := range []string{"tank", "tank", "healer"} {
		f := fixture("tank", role, "dps")
		f.ID, f.Boss = fmt.Sprintf("healer-in-tank-night-%d", i), true
		fights = append(fights, f)
	}
	p := fights[0].Players[1]
	deaths := []model.Death{mt.DeathOf(p, fights[0].ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
	s := playerScore(t, score.Score(fights, deaths, nil, c), p)
	want := []struct {
		role   string
		tenths int64
	}{{"tank", 700}, {"tank", 1000}, {"healer", 1000}}
	if len(s.Fights) != len(want) {
		t.Fatalf("S rows=%d, want 3", len(s.Fights))
	}
	for i, w := range want {
		if fs := s.Fights[i]; fs.Role != w.role || fs.Tenths != model.Some(w.tenths) || fs.Coverage != 100 {
			t.Fatalf("row %d: role=%s tenths=%v coverage=%d, want %s %d/100", i, fs.Role, fs.Tenths, fs.Coverage, w.role, w.tenths)
		}
	}
	if s.Tenths != model.Some(900) || s.Coverage != 100 || s.UnrankedReason != "" {
		t.Fatalf("S: tenths=%v coverage=%d reason=%q, want 900/100/\"\"", s.Tenths, s.Coverage, s.UnrankedReason)
	}
	sum, err := score.NightRoleParts(model.RunRaid, fights, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Role != "tank" || sum.Split {
		t.Fatalf("S's night: role=%q split=%v, want tank", sum.Role, sum.Split)
	}
	checkStream(t, model.RunRaid, fights, c)
}
