package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA07ReliefNight(t *testing.T) {
	c := config(t)
	c.Encounters.Encounters = append(c.Encounters.Encounters, cfg.EncounterRule{ID: 7, Name: "Training", Source: "synthetic", ThreatResetSpellIDs: []int64{777}, ThreatResetMs: i64(3000)})
	a := fixture("tank", "tank", "dps", "dps")
	a.ID = "first"
	b := fixture("dps", "tank", "dps", "dps")
	b.ID = "second"
	p, holder := b.Players[0], b.Players[1]
	boss := model.Actor{ID: b.BossUnits[0]}
	other := mt.Creature("Copper Bell", 55)
	b.BossUnits = append(b.BossUnits, other.ID)
	markOffTank(t, &b, p.ID)
	b.Events = append(b.Events, mt.At(111000).Src(boss).Dst(holder).Damage(11, -1).Landed().Build(), mt.At(112000).Src(boss).Dst(holder).Spell(777, "Reset").Damage(1, 0).Build())
	swing := func(at int64, unit, target model.Actor) model.Event {
		return mt.At(at).Src(unit).Dst(target).Damage(10, -1).Landed().Build()
	}
	play := func(f model.Fight) (model.NightScore, model.FightScore, model.Part) {
		third := a
		third.ID = "third"
		fs := []model.Fight{a, f, third}
		n := score.NewNight(model.RunRaid, fs, nil, c)
		for _, q := range fs {
			n.Fight(q, nil)
		}
		night := playerScore(t, n.Result(), p)
		sum, err := score.NightRoleParts(model.RunRaid, fs, night, c)
		if err != nil || sum.Role != "tank" || sum.Split {
			t.Fatalf("night election: %+v %v", sum, err)
		}
		weights, _ := score.NightContributing(model.RunRaid, fs, night, sum.Role, c)
		if !night.Rank.Present || len(weights) != 3 || night.Fights[0].Role != "tank" || night.Fights[1].Role != "dps" || !partOf(t, night.Fights[1], "activity").NotBuilt || !partOf(t, night.Fights[1], "output").NotBuilt || partOf(t, night.Fights[0], "output").NotBuilt {
			t.Fatalf("role/parts/weight/rank: %v %v", night.Rank, weights)
		}
		return night, night.Fights[1], partOf(t, night.Fights[1], "mechanics")
	}
	// Give tank the boss majority; the relief row must still count as DPS.
	ctl, base, mech := play(b)
	for _, size := range []int{5, 6, 9} {
		swap := b
		swap.Events = append([]model.Event(nil), b.Events...)
		for j := range size {
			e := swing(int64(113000+2000*j), boss, p)
			if j == 1 {
				e = mt.At(e.TimeMs).Src(boss).Dst(p).Miss("PARRY").Sub(model.SubSwingMissed).Build()
			}
			swap.Events = append(swap.Events, e)
		}
		before := append([]model.Event(nil), swap.Events...)
		n, f, m := play(swap)
		if !reflect.DeepEqual(swap.Events, before) {
			t.Fatal("changed caller's events")
		}
		if m.Evidence.Counts["aggro_episodes"] != 0 || m.Evidence.Counts["boss_swings_taken"] != int64(size-1) || m.Tenths != mech.Tenths || f.Tenths != base.Tenths || n.Tenths != ctl.Tenths || n.Coverage != ctl.Coverage || n.Rank != ctl.Rank {
			t.Errorf("%d: swap charged, mechanics %v/%v fight %v/%v night %v/%v rank %v/%v", size, m.Tenths, mech.Tenths, f.Tenths, base.Tenths, n.Tenths, ctl.Tenths, n.Rank, ctl.Rank)
		}
		for _, mode := range []string{"unmarked", "other unit", "handback", "gap", "short", "late"} {
			bad := swap
			bad.Events = append([]model.Event(nil), before...)
			switch mode {
			case "unmarked":
				bad.OffTanks = nil
			case "other unit":
				bad.Events = append(bad.Events, swing(131000, other, p))
			case "handback":
				bad.Events = append(bad.Events, swing(131000, boss, holder), swing(132000, boss, p))
			case "gap":
				bad.Events = append(bad.Events, swing(145000, boss, p))
			case "short":
				bad.Events = bad.Events[:len(b.Events)+4]
			case "late":
				for j := len(b.Events); j < len(bad.Events); j++ {
					bad.Events[j].TimeMs += 3000
				}
			}
			m := partOf(t, fightOf(t, model.RunRaid, bad, 0, c), "mechanics")
			if m.Evidence.Counts["aggro_episodes"] != 1 {
				t.Errorf("%s: %v", mode, m.Evidence.Counts)
			}
		}
	}
}
