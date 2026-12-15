package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// mechanicsPart scores fights as a run of the given kind and returns the
// mechanics part of player i's first fight.
func mechanicsPart(t *testing.T, kind model.RunKind, f model.Fight, i int) model.Part {
	t.Helper()
	c := config(t)
	n := score.NewNight(kind, []model.Fight{f}, nil, c)
	n.Fight(f, nil)
	return part(t, playerScore(t, n.Result(), f.Players[i]), "mechanics")
}

// C1 (1.9.11): boss_swings (aggro episodes) is never measured for a tank, so
// on a raid run it leaves a tank's mechanics coverage denominator. With
// deaths (50) measured and avoidable (30) unmeasured, a tank's mechanics
// coverage is 50/80 = 0.625, not 0.50; dps keep boss_swings in it (deaths 50
// + boss_swings 20 = 0.70). The score value does not move.
func TestCoverage_TankMechanicsExcludesBossSwings(t *testing.T) {
	f := fixture("tank", "tank", "dps", "dps")
	tank := mechanicsPart(t, model.RunRaid, f, 0)
	if tank.Coverage != 62 || tank.Tenths != model.Some(1000) {
		t.Fatalf("raid tank mechanics: coverage=%d tenths=%v, want 62/1000", tank.Coverage, tank.Tenths)
	}
	if _, ok := tank.Evidence.Counts["measured.boss_swings"]; ok {
		t.Fatalf("tank mechanics lists boss_swings: %v", tank.Evidence.Counts)
	}
	// A dungeon run keeps its rule (byte-identical non-raid output).
	if d := mechanicsPart(t, model.RunDungeon, f, 0); d.Coverage != 50 || d.Tenths != model.Some(1000) {
		t.Fatalf("dungeon tank mechanics: coverage=%d tenths=%v, want 50/1000", d.Coverage, d.Tenths)
	}
}

// C1 moves no dps or healer coverage, on either run kind.
func TestCoverage_GoldenDpsHealerUnchanged(t *testing.T) {
	f := fixture("tank", "tank", "dps", "dps", "healer", "healer")
	for _, kind := range []model.RunKind{model.RunRaid, model.RunDungeon} {
		for _, i := range []int{2, 4} {
			p := mechanicsPart(t, kind, f, i)
			if p.Coverage != 70 || p.Evidence.Counts["measured.boss_swings"] != 1 {
				t.Fatalf("kind %v player %d mechanics: coverage=%d counts=%v", kind, i, p.Coverage, p.Evidence.Counts)
			}
		}
	}
}
