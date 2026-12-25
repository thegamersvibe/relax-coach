package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// 1.9.11 R2: an off-tank is not a dps peer. His output on the pull is not
// scored, so his low boss damage must not pull the dps median down for the
// other dps on that pull. Dps boss damage over the 60 s pull: off-tank 6000
// (or 66000), others 12000, 18000 and 24000. With him the median is 15000;
// without him it is 18000 (0.3 per ms) from three peers, and his own damage
// no longer moves anyone else's output.
func TestOffTank_LeavesDpsPeerMedian(t *testing.T) {
	c := config(t)
	boss := mt.Creature("Training Colossus", 42)
	pull := func(mark bool, offTankExtra int64) model.Fight {
		f := fixture("tank", "dps", "dps", "dps", "dps")
		f.Events = append(f.Events,
			mt.At(120000).Src(f.Players[2]).Dst(boss).Damage(6000, -1).Build(),
			mt.At(120000).Src(f.Players[3]).Dst(boss).Damage(12000, -1).Build(),
			mt.At(120000).Src(f.Players[4]).Dst(boss).Damage(18000, -1).Build())
		if offTankExtra > 0 {
			f.Events = append(f.Events, mt.At(120000).Src(f.Players[1]).Dst(boss).Damage(offTankExtra, -1).Build())
		}
		if mark {
			markOffTank(t, &f, f.Players[1].ID)
		}
		return f
	}
	output := func(f model.Fight) model.Part {
		t.Helper()
		return partOf(t, fightOf(t, model.RunRaid, f, 2, c), "output")
	}

	plain := output(pull(false, 0))
	if got := plain.Evidence.Counts["baseline_players"]; got != 4 {
		t.Fatalf("control: unmarked pull baseline_players = %d, want 4 (all dps)", got)
	}

	low, high := output(pull(true, 0)), output(pull(true, 60000))
	for name, p := range map[string]model.Part{"low": low, "high": high} {
		ev := p.Evidence.Counts
		if ev["baseline_players"] != 3 || ev["baseline_damage_num"] != 3 || ev["baseline_damage_den"] != 10 {
			t.Fatalf("%s: baseline players=%d damage=%d/%d, want 3 peers and the median without the off-tank 3/10",
				name, ev["baseline_players"], ev["baseline_damage_num"], ev["baseline_damage_den"])
		}
	}
	if !low.Tenths.Present || low.Tenths != high.Tenths {
		t.Fatalf("the off-tank's damage moved another dps's output: %v vs %v", low.Tenths, high.Tenths)
	}
	if low.Tenths == plain.Tenths {
		t.Fatalf("output %v equals the median-with-off-tank output %v", low.Tenths, plain.Tenths)
	}
}
