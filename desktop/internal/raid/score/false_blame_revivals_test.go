package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// (g') The corpse ends where cfg.Revivals revives the player, not at the raw
// RESURRECT line. P1 dies, a RESURRECT names him, his next sample reads 0
// (contradicted), a pool tick lands on him, a positive sample accepts the
// resurrection, then a live tick: the corpse tick is no warning, so the live
// tick is a first warning and nothing is charged. When the live tick kills
// him, the death is not his own. With no zero sample (the resurrection
// confirmed at its line) the tick between line and accept is a live warning.
func TestFalseBlameContradictedRezCorpseTickIsNoWarning(t *testing.T) {
	boss := fbBoss(fbGharalis)
	sample := func(at, hp int64) model.Event {
		return model.Event{TimeMs: fbStart + at, InfoUnit: fbP(1).ID, HP: model.Some(hp), HPMax: model.Some(10000)}
	}
	rez := fbEvent(4100, model.Resurrect, fbP(4), fbP(1), fbResurrectID)
	t.Run("live_tick", func(t *testing.T) {
		f := fbFight(fbGharalis, fbDied(2000, fbP(1)), rez, sample(4200, 0), fbHit(4500, boss, fbP(1), fbPool, 900), sample(4800, 8000), fbHit(5300, boss, fbP(1), fbPool, 900))
		fbWant(t, fbCounts(t, f, 1, true), "avoidable_damage", 0)
	})
	t.Run("killing_tick", func(t *testing.T) {
		f := fbFight(fbGharalis, fbDied(2000, fbP(1)), rez, sample(4200, 0), fbHit(4500, boss, fbP(1), fbPool, 900), sample(4800, 8000), fbHit(5300, boss, fbP(1), fbPool, 9000), fbDied(5310, fbP(1)))
		p := fbCounts(t, f, 1, true)
		fbWant(t, p, "owned_deaths", 0)
		fbWant(t, p, "avoidable_damage", 0)
	})
	t.Run("confirmed_control", func(t *testing.T) {
		f := fbFight(fbGharalis, fbDied(2000, fbP(1)), rez, sample(4200, 8000), fbHit(4500, boss, fbP(1), fbPool, 900), fbHit(5300, boss, fbP(1), fbPool, 900))
		fbWant(t, fbCounts(t, f, 1, true), "avoidable_damage", 900)
	})
}
