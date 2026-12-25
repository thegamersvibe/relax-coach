package score_test

import (
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// mistakePull scores one pull of a dps (a) with the shipped rules, clean and
// with the mistake, and checks both mechanics parts and both pull scores (the
// only measured part here, so they are equal).
func mistakePull(t *testing.T, c cfg.Config, clean, mistake []model.Event, death bool, want [4]int64) {
	t.Helper()
	var got [4]int64
	for i, extra := range [][]model.Event{clean, append(append([]model.Event{}, clean...), mistake...)} {
		f := fixture("dps", "tank")
		a := f.Players[0]
		f.Events = append(f.Events, extra...)
		sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
		var ds []model.Death
		if death && i == 1 {
			ds = []model.Death{mt.DeathOf(a, f.ID, f.StartMs, model.CauseAvoidable).Owner(model.OwnerPlayer, a.Name).Build()}
		}
		n := playerScore(t, score.Score([]model.Fight{f}, ds, nil, c), a)
		got[2*i], got[2*i+1] = part(t, n, "mechanics").Tenths.V, n.Fights[0].Tenths.V
	}
	if got != want {
		t.Fatalf("clean mechanics, clean pull, mechanics, pull = %v, want %v", got, want)
	}
}

// An own-fault death at the pull costs 100 of the deaths measure:
// (0*50 + 100*20) / 70 = 28.6.
func TestPriceOwnedDeath(t *testing.T) {
	mistakePull(t, config(t), nil, nil, true, [4]int64{1000, 1000, 286, 286})
}

// Avoidable damage of 30% of max health costs 30 of the avoidable measure:
// (100*50 + 70*30 + 100*20) / 100 = 91.
func TestPriceAvoidableDamage(t *testing.T) {
	f := fixture("dps", "tank")
	a, boss := f.Players[0], model.Actor{ID: f.BossUnits[0]}
	mistakePull(t, withRule(config(t), perSpell(900)), []model.Event{maxHealth(a, 101000, 100000)},
		[]model.Event{mt.At(103000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(30000, 0).Build()}, false, [4]int64{1000, 1000, 910, 910})
}

// One aggro episode costs 30 of the boss swings measure:
// (100*50 + 70*20) / 70 = 91.4.
func TestPriceAggroEpisode(t *testing.T) {
	f := fixture("dps", "tank")
	a, boss := f.Players[0], model.Actor{ID: f.BossUnits[0]}
	mistakePull(t, config(t), nil, []model.Event{mt.At(110000).Src(boss).Dst(a).Damage(1, 0).Landed().Build()}, false, [4]int64{1000, 1000, 914, 914})
}
