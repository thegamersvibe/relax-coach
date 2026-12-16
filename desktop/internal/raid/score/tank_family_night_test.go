package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// twoTankNight is the 1.9.11 "two-tank night" at score level: boss pulls
// where player 0 (T) always tanks, player 1 (D) tanks the first dTank pulls
// and is dps on the remaining dDps, and players 2 and 3 are dps throughout.
// Every pull is a kill of the same length, so each weighs 1.
func twoTankNight(dTank, dDps int) []model.Fight {
	var out []model.Fight
	for i := 0; i < dTank+dDps; i++ {
		d := "dps"
		if i < dTank {
			d = "tank"
		}
		f := fixture("tank", d, "dps", "dps")
		f.ID, f.Boss = fmt.Sprintf("tank-family-%02d", i), true
		out = append(out, f)
	}
	return out
}

// R1 (1.9.11): a boss pull a player tanked counts in his night totals
// whatever his night role, at its own role's weights. D is dps on 6 boss
// pulls (output 100 at dps weights: all dps deal the same damage, ratio 1,
// 70 points) and tank on 5 (mechanics 100 at tank weights: no death). His
// night is (6*70 + 5*100)/11 = 83.6, not the dps-only 70.0.
func TestNightRole_BossTankPullsCountForDpsNightRole(t *testing.T) {
	c := tankMechanicsConfig(t)
	fights := twoTankNight(5, 6)
	got := score.Score(fights, nil, nil, c)
	d := playerScore(t, got, fights[0].Players[1])
	if d.Tenths != model.Some(836) || d.Coverage != 100 || d.UnrankedReason != "" {
		t.Fatalf("D: tenths=%v coverage=%d reason=%q, want 836/100/\"\"", d.Tenths, d.Coverage, d.UnrankedReason)
	}
	// The display set is the score's own: all 11 pulls contribute.
	weights, _ := score.NightContributing(model.RunRaid, fights, d, "dps", c)
	if len(weights) != 11 {
		t.Fatalf("D's contributing pulls = %d, want 11 (6 dps + 5 boss tank)", len(weights))
	}
	sum, err := score.NightRoleParts(model.RunRaid, fights, d, c)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Parts["mechanics"] == nil || sum.Parts["output"] == nil {
		t.Fatalf("D's night parts miss the tank pulls' mechanics or the dps output: %v", sum.Parts)
	}
	checkStream(t, model.RunRaid, fights, c)
}

// R1 leaves the election alone: D's fight rows keep their roles, so 6 dps
// pulls against 5 tank pulls still elect dps, here and on the officer page.
func TestNightRole_NightRoleUnchangedByRule(t *testing.T) {
	c := tankMechanicsConfig(t)
	fights := twoTankNight(5, 6)
	got := score.Score(fights, nil, nil, c)
	d := playerScore(t, got, fights[0].Players[1])
	tanks, dps := 0, 0
	for _, fs := range d.Fights {
		switch fs.Role {
		case "tank":
			tanks++
		case "dps":
			dps++
		}
	}
	if tanks != 5 || dps != 6 {
		t.Fatalf("D's fight rows: tank=%d dps=%d, want 5/6", tanks, dps)
	}
	sum, err := score.NightRoleParts(model.RunRaid, fights, d, c)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Role != "dps" || sum.Split || d.UnrankedReason == model.ReasonRoleVaries {
		t.Fatalf("election moved: role=%q split=%v reason=%q", sum.Role, sum.Split, d.UnrankedReason)
	}
}

// A night with no tank-family work for anyone else keeps the night-role
// totals: T tanks every pull, so his night is his tank pulls only.
func TestNightRole_TankNightRoleUnchanged(t *testing.T) {
	c := tankMechanicsConfig(t)
	fights := twoTankNight(5, 6)
	got := score.Score(fights, nil, nil, c)
	tank := playerScore(t, got, fights[0].Players[0])
	if tank.Tenths != model.Some(1000) || len(tank.Fights) != 11 {
		t.Fatalf("T: tenths=%v fights=%d", tank.Tenths, len(tank.Fights))
	}
}

// R3 (1.9.11): the lone-tank check counts anyone who held a boss. T is not
// lone when D (night role dps) tanked a boss pull; without D's tank pulls
// (D tanks trash only) T stays lone. The ranking group stays the night role.
func TestLoneTank_CountsAnyBossHolder(t *testing.T) {
	c := tankMechanicsConfig(t)
	fights := twoTankNight(5, 6)
	got := score.Score(fights, nil, nil, c)
	tank := playerScore(t, got, fights[0].Players[0])
	if !tank.Rank.Present || tank.UnrankedReason != "" {
		t.Fatalf("T with a dps-night boss holder: rank=%v reason=%q", tank.Rank, tank.UnrankedReason)
	}
	checkStream(t, model.RunRaid, fights, c)

	alone := twoTankNight(0, 6)
	trash := fixture("dps", "tank", "dps", "dps")
	trash.ID, trash.Boss = "tank-family-trash", false
	alone = append(alone, trash)
	got = score.Score(alone, nil, nil, c)
	tank = playerScore(t, got, alone[0].Players[0])
	if tank.Rank.Present || tank.UnrankedReason != model.ReasonLoneTank {
		t.Fatalf("T alone on every boss: rank=%v reason=%q", tank.Rank, tank.UnrankedReason)
	}
	checkStream(t, model.RunRaid, alone, c)
}

// A tied election ("role varies") still scores from every fight (sums),
// as before 1.9.11: (5*70 + 5*100)/10 = 85.0.
func TestRoleVaries_Unchanged(t *testing.T) {
	c := tankMechanicsConfig(t)
	fights := twoTankNight(5, 5)
	got := score.Score(fights, nil, nil, c)
	d := playerScore(t, got, fights[0].Players[1])
	if d.UnrankedReason != model.ReasonRoleVaries || d.Tenths != model.Some(850) {
		t.Fatalf("varies night: tenths=%v reason=%q", d.Tenths, d.UnrankedReason)
	}
	checkStream(t, model.RunRaid, fights, c)
}

// R1 is a raid rule: a dungeon run keeps the night-role totals, so D's
// dungeon night stays his 6 dps pulls (70.0).
func TestDungeon_Unchanged(t *testing.T) {
	c := tankMechanicsConfig(t)
	fights := twoTankNight(5, 6)
	n := score.NewNight(model.RunDungeon, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	got := n.Result()
	d := playerScore(t, got, fights[0].Players[1])
	if d.Tenths != model.Some(700) {
		t.Fatalf("dungeon D: tenths=%v, want 700", d.Tenths)
	}
	weights, _ := score.NightContributing(model.RunDungeon, fights, d, "dps", c)
	if len(weights) != 6 {
		t.Fatalf("dungeon D's contributing pulls = %d, want 6", len(weights))
	}
}
