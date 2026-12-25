package score_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"sort"
	"testing"
)

// TestA08SwitchNeverHurtsPeers is the A08 lane's peer test (REVIEW-A08 F3,
// COMPILED D29, owner ruling O1 "never"): exempting a boss or switching
// avoidable damage off never lowers any player's mechanics, fight or night
// score. Before D29, the healer who healed the switched-off damage gained
// answered healing and the other healer's Output share fell.
func TestA08SwitchNeverHurtsPeers(t *testing.T) {
	t.Parallel()
	f := fixture("healer", "healer", "tank", "dps", "dps", "dps")
	f.InstanceID, f.EncounterID = 2981, 3344
	a, b, tank, dps := f.Players[0], f.Players[1], f.Players[2], f.Players[3]
	src := model.Actor{ID: f.BossUnits[0]}
	for _, p := range f.Players {
		f.Events = append(f.Events, maxHealth(p, 111000, 100000))
	}
	f.Events = append(f.Events,
		mt.At(112000).Src(src).Dst(tank).Damage(10000, -1).Build(),
		mt.At(112100).Src(a).Dst(tank).Heal(5000, 0).Build(),
		mt.At(112200).Src(b).Dst(tank).Heal(5000, 0).Build(),
		mt.At(113000).Src(src).Dst(dps).Spell(1315458, "Training hazard").Damage(40000, -1).Build(),
		mt.At(113100).Src(b).Dst(dps).Heal(40000, 0).Build())
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	run := func(s string) []model.NightScore { return score.Score([]model.Fight{f}, nil, nil, officerConfig(t, s)) }
	before := run(`{"enabled":true,"abilities":[],"progressBosses":[]}`)
	for _, doc := range []string{`{"enabled":true,"abilities":[],"progressBosses":[3344]}`, `{"enabled":false,"abilities":[],"progressBosses":[]}`} {
		after := run(doc)
		for i, p := range f.Players {
			x, y := playerScore(t, before, p), playerScore(t, after, p)
			xo, yo := part(t, x, "output"), part(t, y, "output")
			xm, ym := part(t, x, "mechanics"), part(t, y, "mechanics")
			if !x.Tenths.Present || !y.Tenths.Present || !x.Fights[0].Tenths.Present || !y.Fights[0].Tenths.Present {
				t.Errorf("player %d unmeasured", i)
				continue
			}
			if xm.Tenths.V > ym.Tenths.V || x.Tenths.V > y.Tenths.V || x.Fights[0].Tenths.V > y.Fights[0].Tenths.V {
				t.Errorf("%s player %d: answered %d→%d team %d→%d output %v→%v mechanics %v→%v fight %v→%v night %v→%v rank %v→%v", doc, i, xo.Evidence.Counts["answered_effective"], yo.Evidence.Counts["answered_effective"], xo.Evidence.Counts["team_answered"], yo.Evidence.Counts["team_answered"], xo.Tenths, yo.Tenths, xm.Tenths, ym.Tenths, x.Fights[0].Tenths, y.Fights[0].Tenths, x.Tenths, y.Tenths, x.Rank, y.Rank)
			}
		}
	}
}
