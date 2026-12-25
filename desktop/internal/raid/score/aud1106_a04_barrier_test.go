package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA04Barrier(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"dps", "tank"} {
		for _, external := range []bool{false, true} {
			key := "boss_damage"
			if external {
				key = "compared_total"
			}
			t.Run(role+"/"+key, func(t *testing.T) {
				c := tankCellConfig(t)
				f := fixture(role, role, role, "healer", "healer")
				p, h := f.Players[1], f.Players[3]
				if external {
					f.EncounterID = 3062
					f.Specs = map[string]string{p.ID: map[string]string{"dps": "WARRIOR.fury", "tank": "WARRIOR.protection"}[role]}
				}
				boss := mt.Creature("Training Colossus", 42)
				pet := mt.Pet("Ember", p)
				f.Owners = map[string]string{pet.ID: p.ID}
				hit := mt.At(111000).Src(p).Dst(boss).Damage(800, 200).Build()
				hit.Absorbed = model.Some(400)
				zero := mt.At(112000).Src(pet).Dst(boss).Damage(0, -1).Landed().Build()
				zero.Absorbed = model.Some(3200)
				f.Events = append(f.Events, hit, zero,
					model.Event{Kind: model.Missed, TimeMs: 111990, Src: pet, Dst: boss, MissType: "ABSORB", Absorbed: zero.Absorbed},
					mt.At(113000).Src(boss).Dst(p).Absorb(h, 17, 1000).Build(),
					mt.At(114000).Src(p).Dst(h).Absorb(h, 17, 1000).Build(),
					mt.At(115000).Src(p).Dst(mt.Creature("Decoy", 99)).Absorb(boss, 55, 1000).Build())
				run := func() []model.NightScore { return score.Score([]model.Fight{f}, nil, nil, c) }
				before := run()
				active, err := score.ActiveTimes(f, c)
				if err != nil {
					t.Fatal(err)
				}
				f.Events = append(f.Events, mt.At(111000).Src(p).Dst(boss).Absorb(boss, 55, 400).Build(), mt.At(112000).Src(pet).Dst(boss).Absorb(boss, 55, 3200).Build())
				after := run()
				if got, err := score.ActiveTimes(f, c); err != nil || !reflect.DeepEqual(got, active) {
					t.Fatal("activity changed", err)
				}
				if !reflect.DeepEqual(part(t, playerScore(t, before, h), "output"), part(t, playerScore(t, after, h), "output")) {
					t.Fatal("healer Output changed")
				}
				a, b := playerScore(t, before, p), playerScore(t, after, p)
				x, y := part(t, a, "output"), part(t, b, "output")
				if x.Evidence.Counts[key] != 6600 || y.Evidence.Counts[key] != 10200 {
					t.Errorf("%s: got %v -> %v, want 6600 -> 10200", key, x.Evidence.Counts[key], y.Evidence.Counts[key])
				}
				if external && (!y.Tenths.Present || y.Tenths.V <= x.Tenths.V) {
					t.Error("comparison did not improve")
				}
			})
		}
	}
}

func TestA04BarrierBreaksTie(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps", "dps")
	p := f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	before := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p)
	f.Events = append(f.Events, mt.At(112000).Src(p).Dst(boss).Absorb(boss, 55, 1200).Build())
	after := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p)
	x, y := part(t, before, "output"), part(t, after, "output")
	if x.Tenths != model.Some(700) || y.Tenths != model.Some(900) || y.Provisional || !after.Fights[0].Tenths.Present || after.Fights[0].Tenths.V <= before.Fights[0].Tenths.V || !after.Tenths.Present || after.Tenths.V <= before.Tenths.V || after.Rank != model.Some(1) || after.UnrankedReason != "" {
		t.Fatalf("output %v -> %v; fight %v -> %v; night %v -> %v; rank %v -> %v (%s)", x.Tenths, y.Tenths, before.Fights[0].Tenths, after.Fights[0].Tenths, before.Tenths, after.Tenths, before.Rank, after.Rank, after.UnrankedReason)
	}
}
