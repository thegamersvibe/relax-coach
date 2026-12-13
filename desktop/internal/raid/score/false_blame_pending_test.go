package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// PENDING RULING (hermes): P1 dies, a RESURRECT names him, his next sample
// reads 0 and no positive sample follows before the fight ends. Two pool
// ticks land on him inside the reaction window. مانع's recommendation: he
// stays a corpse to the fight end, so neither tick is a warning or charged.
// At d4430f2 the corpse stops at the RESURRECT line: the first tick warns
// and the second is charged (avoidable_damage=900).
func TestFalseBlameNeverAcceptedRezCorpseRunsToTheFightEnd(t *testing.T) {
	t.Skip("pending ruling")
	boss := fbBoss(fbGharalis)
	sample := model.Event{TimeMs: fbStart + 4200, InfoUnit: fbP(1).ID, HP: model.Some(0), HPMax: model.Some(10000)}
	f := fbFight(fbGharalis, fbDied(2000, fbP(1)), fbEvent(4100, model.Resurrect, fbP(4), fbP(1), fbResurrectID), sample, fbHit(4500, boss, fbP(1), fbPool, 900), fbHit(5300, boss, fbP(1), fbPool, 900))
	fbWant(t, fbCounts(t, f, 1, true), "avoidable_damage", 0)
}
