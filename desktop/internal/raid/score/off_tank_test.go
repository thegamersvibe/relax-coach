package score_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// markOffTank sets f.OffTanks[id] (1.9.11 R2), the per-pull set the fights
// package settles. It goes through reflect so these tests build before the
// field exists and fail for the missing field, not for a build error.
func markOffTank(t *testing.T, f *model.Fight, id string) {
	t.Helper()
	v := reflect.ValueOf(f).Elem().FieldByName("OffTanks")
	if !v.IsValid() {
		t.Fatal("model.Fight has no OffTanks set (1.9.11 R2)")
	}
	if v.IsNil() {
		v.Set(reflect.MakeMap(v.Type()))
	}
	v.SetMapIndex(reflect.ValueOf(id), reflect.ValueOf(true))
}

const offTankFlag = "offTank"

// rowOf is p's row on fight id when the night holds fights in order.
func rowOf(t *testing.T, kind model.RunKind, fights []model.Fight, p model.Actor, id string, c cfg.Config) model.FightScore {
	t.Helper()
	n := score.NewNight(kind, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	for _, fs := range playerScore(t, n.Result(), p).Fights {
		if fs.FightID == id {
			return fs
		}
	}
	t.Fatalf("no row on %s", id)
	return model.FightScore{}
}

// 3: an off-tank's boss pull carries the offTank flag; output and activity
// are not built, so they leave the coverage denominator; the score comes
// from mechanics, utility and preparation at dps weights; mechanics is the
// pull's core part.
func TestOffTank_NoOutputActivity(t *testing.T) {
	c := config(t)
	f := fixture("tank", "dps", "dps")
	plain := f
	markOffTank(t, &f, f.Players[1].ID)
	fs := fightOf(t, model.RunRaid, f, 1, c)
	if fs.Role != "dps" || !slices.Contains(fs.Flags, offTankFlag) {
		t.Fatalf("role=%q flags=%v, want dps with %s", fs.Role, fs.Flags, offTankFlag)
	}
	if fs.UnrankedReason != "" {
		t.Fatalf("core part not satisfied by mechanics: %q", fs.UnrankedReason)
	}
	for _, name := range []string{"output", "activity"} {
		if p := partOf(t, fs, name); !p.NotBuilt || p.Tenths.Present {
			t.Fatalf("%s: %+v, want not built", name, p)
		}
	}
	if p := partOf(t, fs, "mechanics"); !p.Tenths.Present {
		t.Fatal("mechanics not measured")
	}
	// Coverage is not reduced: output and activity leave the denominator, so
	// the row equals the same pull unmarked with zero dps weight on both.
	zero := config(t)
	zero.Scoring.Weights.DPS.Output, zero.Scoring.Weights.DPS.Activity = 0, 0
	if ctl := fightOf(t, model.RunRaid, plain, 1, zero); fs.Coverage != ctl.Coverage || fs.Tenths != ctl.Tenths {
		t.Fatalf("coverage/tenths %d/%v, want %d/%v (mechanics, utility, preparation at dps weights)", fs.Coverage, fs.Tenths, ctl.Coverage, ctl.Tenths)
	}
	// The other dps on the pull is untouched.
	if other := fightOf(t, model.RunRaid, f, 2, c); slices.Contains(other.Flags, offTankFlag) || partOf(t, other, "output").NotBuilt {
		t.Fatalf("unmarked dps changed: %+v", other)
	}
}

// 4: an off-tank pull counts in the night totals of a tank night role, like
// a boss pull tanked counts in any night role (R1(b)).
func TestOffTank_CountsInTankNightTotals(t *testing.T) {
	c := config(t)
	var fights []model.Fight
	for i := 0; i < 5; i++ {
		roles := []string{"tank", "dps", "dps"}
		if i == 4 {
			roles = []string{"dps", "tank", "dps"}
		}
		f := fixture(roles...)
		f.ID, f.Boss = fmt.Sprintf("off-tank-night-%d", i), true
		if i == 4 {
			markOffTank(t, &f, f.Players[0].ID)
		}
		fights = append(fights, f)
	}
	got := score.Score(fights, nil, nil, c)
	tank := playerScore(t, got, fights[0].Players[0])
	weights, _ := score.NightContributing(model.RunRaid, fights, tank, "tank", c)
	if len(weights) != 5 || weights[fights[4].ID] == nil {
		t.Fatalf("tank night contributing pulls = %d, want 5 with the off-tank pull", len(weights))
	}
	sum, err := score.NightRoleParts(model.RunRaid, fights, tank, c)
	if err != nil || sum.Role != "tank" {
		t.Fatalf("night parts: %v role=%q", err, sum.Role)
	}
	checkStream(t, model.RunRaid, fights, c)
}

// 5: a death on the off-tank pull still lowers Mechanics.
func TestOffTank_DeathsStillCount(t *testing.T) {
	c := config(t)
	f := fixture("tank", "dps", "dps")
	markOffTank(t, &f, f.Players[1].ID)
	p := f.Players[1]
	deaths := []model.Death{mt.DeathOf(p, f.ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
	score1 := func(d []model.Death) model.FightScore {
		n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, c)
		n.Fight(f, d)
		return playerScore(t, n.Result(), p).Fights[0]
	}
	alive, dead := score1(nil), score1(deaths)
	if !slices.Contains(dead.Flags, offTankFlag) {
		t.Fatalf("flags %v, want %s", dead.Flags, offTankFlag)
	}
	a, d := partOf(t, alive, "mechanics"), partOf(t, dead, "mechanics")
	if !a.Tenths.Present || !d.Tenths.Present || d.Tenths.V >= a.Tenths.V {
		t.Fatalf("mechanics alive=%v dead=%v, want the death to lower it", a.Tenths, d.Tenths)
	}
}

// 10 (score side): only raid boss pulls are off-tank pulls; a marked trash
// pull and a marked dungeon boss pull score as normal dps.
func TestOffTank_TrashUnaffected(t *testing.T) {
	c := config(t)
	boss := fixture("tank", "dps", "dps")
	markOffTank(t, &boss, boss.Players[1].ID)
	if fs := fightOf(t, model.RunRaid, boss, 1, c); !slices.Contains(fs.Flags, offTankFlag) {
		t.Fatalf("control: raid boss pull flags %v, want %s", fs.Flags, offTankFlag)
	}
	trash := boss
	trash.ID, trash.Boss = "marked-trash", false
	if fs := rowOf(t, model.RunRaid, []model.Fight{boss, trash}, boss.Players[1], trash.ID, c); slices.Contains(fs.Flags, offTankFlag) || partOf(t, fs, "output").NotBuilt {
		t.Fatalf("trash pull: %+v, want normal dps", fs)
	}
	if fs := fightOf(t, model.RunDungeon, boss, 1, c); slices.Contains(fs.Flags, offTankFlag) || partOf(t, fs, "output").NotBuilt {
		t.Fatalf("dungeon pull: %+v, want normal dps", fs)
	}
}

// 12: a dps who only off-tanked adds is not a second tank: T stays lone.
func TestLoneTank_OffTankDoesNotCount(t *testing.T) {
	c := config(t)
	var fights []model.Fight
	for i := 0; i < 3; i++ {
		f := fixture("tank", "dps", "dps")
		f.ID, f.Boss = fmt.Sprintf("lone-off-tank-%d", i), true
		markOffTank(t, &f, f.Players[1].ID)
		fights = append(fights, f)
	}
	got := score.Score(fights, nil, nil, c)
	if fs := playerScore(t, got, fights[0].Players[1]).Fights[0]; !slices.Contains(fs.Flags, offTankFlag) {
		t.Fatalf("control: D flags %v, want %s", fs.Flags, offTankFlag)
	}
	if tank := playerScore(t, got, fights[0].Players[0]); tank.UnrankedReason != model.ReasonLoneTank {
		t.Fatalf("T reason %q, want %q", tank.UnrankedReason, model.ReasonLoneTank)
	}
}
