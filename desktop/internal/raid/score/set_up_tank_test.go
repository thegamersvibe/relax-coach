package score_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// tankCellConfig is foreverConfig with a public number for a tank spec: the
// WARRIOR.fury cell again as WARRIOR.protection. Since scoring 1.14.0 a tank
// with any other talents is never compared with a public number.
func tankCellConfig(t *testing.T) cfg.Config {
	t.Helper()
	c := foreverConfig(t)
	cell, profile := c.Forever.Cells[0], "WARRIOR.protection"
	if *cell.Profile != "WARRIOR.fury" {
		t.Fatal("fixture: the first cell is not the fury one")
	}
	cell.Profile = &profile
	c.Forever.Cells = append(c.Forever.Cells, cell)
	return c
}

// A tank with damage talents is compared with our other tanks, never with
// the public number of damage dealers. Alone he has no Output and no Activity.
func TestSetUpTankWithDamageTalents(t *testing.T) {
	c := foreverConfig(t)
	f := cellTankFight("kill", 1, "tank", "tank", "dps")
	f.Specs[f.Players[0].ID] = "WARRIOR.fury"
	if p := partOf(t, fightOf(t, model.RunRaid, f, 0, c), "output"); p.Baseline != "role" || p.Tenths != model.Some(700) {
		t.Errorf("next to a second tank: %+v, want 70 against our tanks", p)
	}
	f = cellTankFight("kill", 1, "tank", "dps", "dps")
	f.Specs[f.Players[0].ID] = "WARRIOR.fury"
	alone := fightOf(t, model.RunRaid, f, 0, c)
	for _, name := range []string{"output", "activity"} {
		if p := partOf(t, alone, name); p.Tenths.Present || p.Evidence.Counts[score.NoRolePeer] != 1 {
			t.Errorf("alone, %s: %+v, want nobody to compare with", name, p)
		}
	}
	// Activity, with public shares for his spec in the file.
	sc, plain := shareConfig(t, shareCells), shareConfig(t, nil)
	pull := shareFight(true, shareRow{"tank", "WARRIOR.fury", 36000}, shareRow{"tank", "WARRIOR.fury", 30000})
	wantToday(t, shareParts(t, pull, sc)[0], shareParts(t, pull, plain)[0])
}

// The guard: with less than 10% of the damage dealers' damage on the boss our
// own comparison gives no Output. A tank's damage does not count, a public
// number is not affected.
func TestOutputGuardBossShare(t *testing.T) {
	pull := func(add int64) model.Fight {
		f := fixture("dps", "dps", "tank")
		mob := mt.Creature("Decoy", 99)
		for _, p := range f.Players[:2] {
			f.Events = append(f.Events, mt.At(120000).Src(p).Dst(mob).Damage(54000, 0).Build())
		}
		f.Events = append(f.Events, mt.At(121000).Src(f.Players[0]).Dst(mob).Damage(add, 0).Build(),
			mt.At(121000).Src(f.Players[2]).Dst(mob).Damage(900000, 0).Build())
		return f
	}
	c := config(t)
	at := partOf(t, fightOf(t, model.RunRaid, pull(0), 1, c), "output")
	if at.Tenths != model.Some(700) || at.Baseline != "role" {
		t.Errorf("at 10%%: %+v, want 70", at)
	}
	under := partOf(t, fightOf(t, model.RunRaid, pull(1), 1, c), "output")
	if under.Tenths.Present || under.Evidence.Counts["boss_damage"] != 6000 {
		t.Errorf("under 10%%: %+v, want no Output and the count kept", under)
	}
	f := pull(1)
	f.EncounterID, f.Specs = 3062, map[string]string{f.Players[1].ID: "WARRIOR.fury"}
	if p := partOf(t, fightOf(t, model.RunRaid, f, 1, foreverConfig(t)), "output"); !p.Tenths.Present || !model.IsExternalBaseline(p.Baseline) {
		t.Errorf("public number: %+v, want it scored", p)
	}
}

// addTankNight is four boss kills. Player 0 has the given role on the first
// three and dies on the second; on the fourth he is a tank who held only adds.
func addTankNight(t *testing.T, role string, once bool) model.NightScore {
	t.Helper()
	c := config(t)
	var fights []model.Fight
	deaths := map[string][]model.Death{}
	for i := 0; i < 4; i++ {
		f := at(fixture(role, "tank", "tank", "healer", "healer", "dps"), int64(i)*200000, fmt.Sprintf("add-tank-%d", i), 1)
		p := f.Players[0]
		if i == 3 {
			f.Roles[p.ID] = "tank"
			if once { // the same row with role tank and no flag is only a tank pull
				markOffTank(t, &f, p.ID)
			}
		}
		if i != 3 {
			deaths[f.ID] = []model.Death{mt.DeathOf(p, f.ID, f.StartMs+30000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
		}
		fights = append(fights, f)
	}
	n := score.NewNight(model.RunRaid, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, deaths[f.ID])
	}
	return playerScore(t, n.Result(), fights[0].Players[0])
}

// A pull on which a player set up as a tank held adds counts once in his
// night, with night role tank and with night role healer.
func TestAddTankPullCountsOnce(t *testing.T) {
	for role := range map[string]bool{"tank": true, "healer": true} {
		t.Run(role, func(t *testing.T) {
			ns := addTankNight(t, role, true)
			last := ns.Fights[3]
			if last.Role != "tank" || !slices.Contains(last.Flags, offTankFlag) {
				t.Fatalf("fixture: last pull %q %v", last.Role, last.Flags)
			}
			// The night is the mean of its pulls, each at its own coverage.
			// The rows carry whole coverage points, so allow half a point.
			var sum, all int64
			for _, fs := range ns.Fights {
				sum += fs.Tenths.V * int64(fs.Coverage)
				all += int64(fs.Coverage)
			}
			twice := (sum + last.Tenths.V*int64(last.Coverage)) / (all + int64(last.Coverage))
			want := sum / all
			if twice-want < 20 {
				t.Fatalf("fixture cannot tell once (%d) from twice (%d)", want, twice)
			}
			if d := ns.Tenths.V - want; d < -5 || d > 5 {
				t.Errorf("night %v, want about %d (twice would be %d)", ns.Tenths, want, twice)
			}
		})
	}
}

// A night of nothing but add-tank pulls has the same coverage and the same
// reason as with role dps, which is what it was before.
func TestAddTankOnlyNightCoverage(t *testing.T) {
	c := config(t)
	night := func(role string) model.NightScore {
		var fights []model.Fight
		for i := 0; i < 3; i++ {
			f := at(fixture(role, "tank", "tank", "dps", "dps"), int64(i)*200000, fmt.Sprintf("only-adds-%d", i), 1)
			markOffTank(t, &f, f.Players[0].ID)
			fights = append(fights, f)
		}
		checkStream(t, model.RunRaid, fights, c)
		return playerScore(t, score.Score(fights, nil, nil, c), fights[0].Players[0])
	}
	before, after := night("dps"), night("tank")
	if before.Coverage != 0 || after.Coverage != before.Coverage || after.Rank.Present || !after.Tenths.Present {
		t.Errorf("coverage %d -> %d, rank %v, score %v; want 0, unranked, with a score", before.Coverage, after.Coverage, after.Rank, after.Tenths)
	}
}

// An add tank is no second tank to compare with.
func TestAddTankIsNoSecondTank(t *testing.T) {
	f := fixture("tank", "tank", "dps", "dps")
	markOffTank(t, &f, f.Players[1].ID)
	fs := fightOf(t, model.RunRaid, f, 0, config(t))
	if p := partOf(t, fs, "output"); p.Tenths.Present || p.Evidence.Counts[score.NoRolePeer] != 1 {
		t.Errorf("output %+v, want nobody to compare with", p)
	}
	if ns := score.Score([]model.Fight{f}, nil, nil, config(t)); playerScore(t, ns, f.Players[0]).UnrankedReason != model.ReasonLoneTank {
		t.Error("the boss tank is not the only tank any more")
	}
}
