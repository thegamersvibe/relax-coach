package score_test

import (
	"math"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA04OneSecondAlive(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps")
	p := f.Players[0]
	for i := range f.Events {
		if f.Events[i].Src.ID == p.ID {
			f.Events[i].TimeMs = f.StartMs + 500
		}
	}
	f.Events = append(f.Events, mt.At(f.StartMs+1000).Dst(p).Died(0).Build())
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p)
	o := part(t, n, "output")
	if o.Evidence.Counts["alive_ms"] != 1000 || o.Evidence.Counts["fight_ms"] != 60000 || o.Evidence.Counts["baseline_players"] != 2 || !o.Provisional || o.Tenths != model.Some(700) || !n.Tenths.Present || !n.Rank.Present {
		t.Fatal(o, n.UnrankedReason)
	}
}

func TestA04EffectiveRateNeverWraps(t *testing.T) {
	c := config(t)
	for _, shield := range []bool{false, true} {
		f := fixture("dps", "dps", "dps")
		p := f.Players[2]
		boss := model.Actor{ID: f.BossUnits[0]}
		f.Events = append(f.Events, mt.At(111000).Src(p).Dst(boss).Damage(50, 20).Build())
		run := func() model.NightScore { return playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p) }
		before := run()
		if x := part(t, before, "output").Evidence.Counts["boss_damage"]; x != 6030 {
			t.Fatal("overkill not subtracted once", x)
		}
		e := mt.At(112000).Src(p).Dst(boss).Damage(math.MaxInt64, -1).Build()
		if shield {
			e = mt.At(112000).Src(p).Dst(boss).Absorb(boss, 55, math.MaxInt64).Build()
		}
		f.Events = append(f.Events, e)
		after := run()
		o := part(t, after, "output")
		if o.Evidence.Counts["boss_damage"] != math.MaxInt64 || o.Tenths != model.Some(1000) || after.Fights[0].Tenths.V < before.Fights[0].Tenths.V || after.Tenths.V < before.Tenths.V || after.Rank != model.Some(1) {
			t.Errorf("shield %t: damage %d, Output %v, night %v -> %v, rank %v", shield, o.Evidence.Counts["boss_damage"], o.Tenths, before.Tenths, after.Tenths, after.Rank)
		}
	}
}
