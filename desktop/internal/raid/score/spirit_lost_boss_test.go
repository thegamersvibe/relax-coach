package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.12.0, fix 2: the lost-boss death of a priest who became a spirit
// is stamped at the hit that killed him. It frees the others from the boss's
// swings like any lost-boss death: P1's at 9600, and P1's at 11000 in the
// grace it opens. Control: a warrior with the same lines dies at his death
// line, where no tank lost the boss, and P1 is charged.
func TestAggroLostBossSpiritDeath(t *testing.T) {
	boss := fbBoss(fbGharalis)
	for _, tc := range []struct {
		class string
		want  int64
	}{{"PRIEST", 0}, {"WARRIOR", 1}} {
		t.Run(tc.class, func(t *testing.T) {
			lethal := fbSwing(10500, boss, fbP(2))
			lethal.InfoUnit, lethal.HP, lethal.HPMax = fbP(2).ID, model.Some(0), model.Some(10000)
			f := fbFight(fbGharalis, fbHit(500, fbP(3), boss, 0, 500), fbHit(600, fbP(1), boss, 0, 500), fbHit(600, fbP(2), boss, 0, 500), fbSwing(1000, boss, fbP(3)),
				fbSwing(9000, boss, fbP(2)), fbSwing(9600, boss, fbP(1)), fbSwing(10000, boss, fbP(2)), lethal, fbSwing(11000, boss, fbP(1)), fbDied(25500, fbP(2)))
			f.Classes = map[string]string{fbP(2).ID: tc.class}
			ds, _, _, err := death.Review(f, f.EndMs+60000, config(t))
			if err != nil {
				t.Fatal(err)
			}
			if len(ds) != 1 || (ds[0].Cause == model.CauseLostBoss) != (tc.want == 0) {
				t.Fatalf("deaths %+v", ds)
			}
			fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", tc.want)
		})
	}
}
