package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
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

// A priest whose spirit ended comes back, with or without a resurrection line,
// and is soon killed because the tank lost the boss. P1, hit in the grace that
// death opens, keeps all of his Mechanics.
func TestAggroLostBossSecondSpiritDeath(t *testing.T) {
	boss, priest := fbBoss(fbGharalis), fbP(2)
	at := func(e model.Event, hp int64) model.Event {
		e.InfoUnit, e.HP, e.HPMax = priest.ID, model.Some(hp), model.Some(10000)
		return e
	}
	for _, logged := range []bool{false, true} {
		es := []model.Event{at(fbHit(20000, boss, priest, 100, 100), 0), at(fbHit(21000, boss, priest, 100, 100), 10000), fbDied(35000, priest)}
		if logged {
			es = append(es, fbRez(37000, priest))
		}
		es = append(es, at(fbHit(38000, boss, priest, 100, 100), 3000),
			fbHit(40500, fbP(3), boss, 0, 500), fbHit(40600, fbP(1), boss, 0, 500), fbHit(40600, priest, boss, 0, 500), fbSwing(41000, boss, fbP(3)),
			at(fbSwing(49000, boss, priest), 2000), fbSwing(49200, boss, fbP(1)), at(fbSwing(49500, boss, priest), 1000), at(fbSwing(50000, boss, priest), 0),
			fbSwing(50500, boss, fbP(1)), at(fbHit(51500, boss, priest, 100, 100), 10000))
		f := fbFight(fbGharalis, es...)
		f.Classes, f.Roles[priest.ID] = map[string]string{priest.ID: "PRIEST"}, "healer"
		ds, _, _, err := death.Review(f, f.EndMs+60000, config(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(ds) != 2 || ds[0].TimeMs-f.StartMs != 20000 || ds[1].TimeMs-f.StartMs != 50000 || ds[1].Cause != model.CauseLostBoss {
			t.Errorf("resurrection line %v: deaths %+v", logged, ds)
		}
		n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, config(t))
		n.Fight(f, ds)
		if p := part(t, playerScore(t, n.Result(), fbP(1)), "mechanics"); p.Tenths != model.Some(1000) {
			t.Errorf("resurrection line %v: Mechanics %v %v, want 1000", logged, p.Tenths, p.Evidence.Counts)
		}
	}
}
