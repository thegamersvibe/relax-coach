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
	// A death of his the verdict owns to him (pulled aggro) keeps its charge.
	pulled := fbFight(fbGharalis, fbHit(500, fbP(1), boss, 0, 500), fbHit(600, fbP(3), boss, 0, 500), fbSwing(2000, boss, fbP(1)), fbSwing(2500, boss, fbP(1)), fbDied(3000, fbP(1)))
	if ds, _, _, err := death.Review(pulled, pulled.EndMs+60000, config(t)); err != nil || len(ds) != 1 || ds[0].Cause != model.CausePulledAggro {
		t.Fatalf("fixture must be a pulled-aggro death: %+v %v", ds, err)
	}
	fbWant(t, fbCounts(t, pulled, 1, true), "aggro_episodes", 1)
}

// After any tank's death a non-tank's boss swings are not charged until
// another tank takes a boss swing (landed or missed: he has the target) or
// death.aggro_tank_death_grace_ms passes (inclusive). P3 (main tank) dies at
// 5000; P6 is the off-tank.
func TestAggroTankDeathGrace(t *testing.T) {
	boss := fbBoss(fbGharalis)
	if g := config(t).Scoring.Death.AggroTankDeathGraceMs; g != 5000 {
		t.Fatalf("rows assume a 5000 ms grace, rules say %d", g)
	}
	missed := func(at int64, dst model.Actor) model.Event {
		return fbEvent(at, model.Missed, boss, dst, 0)
	}
	every := func(from, to, step int64) []model.Event {
		var ev []model.Event
		for at := from; at <= to; at += step {
			ev = append(ev, fbSwing(at, boss, fbP(1)))
		}
		return ev
	}
	for _, tc := range []struct {
		name string
		ev   []model.Event
		want int64
	}{
		{"off-tank taunts 2 s later", []model.Event{fbSwing(5500, boss, fbP(1)), fbSwing(7500, boss, fbP(6))}, 0},
		{"no taunt for 7 s: charged after the grace", every(6000, 12000, 1000), 1},
		{"swing at exactly the grace ms", []model.Event{fbSwing(10000, boss, fbP(1))}, 0},
		{"swing 1 ms after the grace", []model.Event{fbSwing(10001, boss, fbP(1))}, 1},
		{"off-tank regains: grace ends", []model.Event{fbSwing(5500, boss, fbP(1)), fbSwing(6000, boss, fbP(6)), fbSwing(7000, boss, fbP(1))}, 1},
		{"a missed swing on the off-tank regains too", []model.Event{fbSwing(5500, boss, fbP(1)), missed(6000, fbP(6)), fbSwing(7000, boss, fbP(1))}, 1},
		{"a swing on the dead tank does not regain", []model.Event{fbSwing(6000, boss, fbP(3)), fbSwing(7000, boss, fbP(1))}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := append([]model.Event{fbSwing(1000, boss, fbP(3)), fbSwing(1500, boss, fbP(6)), fbDied(5000, fbP(3))}, tc.ev...)
			f := fbFight(fbGharalis, ev...)
			f.Roles[fbP(6).ID] = "tank"
			fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", tc.want)
		})
	}
}
