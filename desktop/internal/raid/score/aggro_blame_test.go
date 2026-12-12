package score_test

// False blame on the aggro measure: a boss swing on a non-tank is never
// charged as an aggro episode when the app itself says someone else caused
// it. Synthetic fixtures (P1-P6), run through death.Review and score.Score
// with the shipped rules.
import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func fbSwing(at int64, src, dst model.Actor) model.Event {
	e := fbHit(at, src, dst, 0, 1000)
	e.Stream = model.SwingLanded
	return e
}

// After the wipe call nothing is charged, as for avoidable damage and the
// deaths (the same cfg.WipeCall cutoff, strict: a swing at the call's own
// millisecond is still before it, as a death there is not after the call).
// P4, the only healer, dies at 2000: the wipe is called there.
func TestAggroNotChargedAfterWipeCall(t *testing.T) {
	boss := fbBoss(fbGharalis)
	for _, tc := range []struct {
		name string
		at   int64
		want int64
	}{
		{"before the call", 1500, 1},
		{"at the call ms", 2000, 1},
		{"after the call", 3000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbSwing(1000, boss, fbP(3)), fbDied(2000, fbP(4)), fbSwing(tc.at, boss, fbP(1)))
			f.Success = model.Some(0)
			fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", tc.want)
		})
	}
}

// The tank stops hitting the boss for longer than death.lost_boss_gap_ms and
// the boss kills P1: the death verdict owns it to the tank (tank lost the
// boss), so the swings of that run are no aggro episode of P1's. A run the
// death engine did not judge (P1 survives) is still charged.
func TestAggroNotChargedWhenTankLostBoss(t *testing.T) {
	boss := fbBoss(fbGharalis)
	build := func(dies bool) model.Fight {
		ev := []model.Event{fbHit(500, fbP(3), boss, 0, 500), fbHit(600, fbP(1), boss, 0, 500), fbSwing(1000, boss, fbP(3))}
		for i := int64(0); i < 4; i++ {
			ev = append(ev, fbSwing(9000+i*500, boss, fbP(1)))
		}
		if dies {
			ev = append(ev, fbDied(10600, fbP(1)))
		}
		return fbFight(fbGharalis, ev...)
	}
	f := build(true)
	ds, _, _, err := death.Review(f, f.EndMs+60000, config(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || ds[0].Cause != model.CauseLostBoss || len(ds[0].Owners) != 1 || ds[0].Owners[0] != "P3" {
		t.Fatalf("fixture must be a tank-lost-boss death owned by P3: %+v", ds)
	}
	fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", 0)
	fbWant(t, fbCounts(t, build(false), 1, true), "aggro_episodes", 1)
}
