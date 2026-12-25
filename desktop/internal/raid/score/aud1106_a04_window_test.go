package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA04Window(t *testing.T) {
	for _, key := range []string{"boss_damage", "compared_total"} {
		t.Run(key, func(t *testing.T) {
			c := foreverConfig(t)
			f := fixture("dps", "dps", "dps")
			p := f.Players[1]
			clock := "fight_ms"
			if key == "compared_total" {
				f.EncounterID = 3062
				f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
				clock = "compared_ms"
			}
			f.EndMs += 20 // local marker later than the server duration
			end := f.StartMs + f.DurationMs.V
			boss := model.Actor{ID: f.BossUnits[0]}
			pet := mt.Pet("Lantern", p)
			f.Owners = map[string]string{pet.ID: p.ID}
			f.Events = append(f.Events, mt.At(f.StartMs).Src(p).Dst(boss).Damage(150, 0).Build(),
				mt.At(end).Src(pet).Dst(boss).Damage(250, -1).Landed().Build(), mt.At(end).Src(p).Dst(boss).Absorb(boss, 51, 200).Build())
			run := func() model.NightScore { return playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p) }
			want := run()
			for _, at := range []int64{f.StartMs - 1, end + 1, f.EndMs + 1} {
				f.Events = append(f.Events, mt.At(at).Src(pet).Dst(boss).Damage(9000, 100).Landed().Build(), mt.At(at).Src(p).Dst(boss).Absorb(boss, 51, 500).Build())
			}
			got := run()
			x, y := part(t, want, "output"), part(t, got, "output")
			if x.Evidence.Counts[key] != 6600 || x.Evidence.Counts[clock] != 60000 || !reflect.DeepEqual(x, y) || want.Fights[0].Tenths != got.Fights[0].Tenths || want.Tenths != got.Tenths || want.Rank != got.Rank || want.UnrankedReason != got.UnrankedReason {
				t.Fatalf("outside events changed Output or score: %v -> %v; night %v -> %v", x.Evidence.Counts, y.Evidence.Counts, want.Tenths, got.Tenths)
			}
		})
	}
}
