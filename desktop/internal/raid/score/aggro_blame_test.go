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
	t.Parallel()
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

// The tank-death grace is kept per boss unit. Two boss units: P3 tanks
// boss1, P6 tanks boss2; P3 dies at 5000 and boss1 turns to P1 at 6000.
// Boss2 still swinging at P6 does not end boss1's grace; boss1 itself
// swinging at P6 does.
func TestAggroTankDeathGracePerBossUnit(t *testing.T) {
	b1 := fbBoss(fbGharalis)
	b2 := model.Actor{ID: "Creature-0-0-0-0-254472-00000001", Name: "Synthetic boss 2", Flags: 0xa48}
	for _, tc := range []struct {
		name string
		at   model.Event
		want int64
	}{
		{"boss2 keeps hitting the off-tank", fbSwing(5500, b2, fbP(6)), 0},
		{"control: boss1 swings the off-tank", fbSwing(5500, b1, fbP(6)), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbSwing(1000, b1, fbP(3)), fbSwing(1500, b2, fbP(6)), fbDied(5000, fbP(3)), tc.at, fbSwing(6000, b1, fbP(1)))
			f.BossUnits = append(f.BossUnits, b2.ID)
			f.Roles[fbP(6).ID] = "tank"
			fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", tc.want)
		})
	}
}

// When a death verdict says the tank lost the boss, the boss's swings on
// every non-tank in that verdict's window are free, the survivors' too: the
// boss turns from P3 to P2 (who dies, tank lost the boss) and swings P1 (who
// survives) on the way. Without the verdict (P2 lives) P1 is charged.
func TestAggroLostBossFreesSurvivors(t *testing.T) {
	boss := fbBoss(fbGharalis)
	build := func(dies bool) model.Fight {
		ev := []model.Event{fbHit(500, fbP(3), boss, 0, 500), fbHit(600, fbP(1), boss, 0, 500), fbHit(600, fbP(2), boss, 0, 500), fbSwing(1000, boss, fbP(3)),
			fbSwing(9000, boss, fbP(2)), fbSwing(9600, boss, fbP(1)), fbSwing(10000, boss, fbP(2)), fbSwing(10500, boss, fbP(2))}
		if dies {
			ev = append(ev, fbDied(10600, fbP(2)))
		}
		return fbFight(fbGharalis, ev...)
	}
	f := build(true)
	ds, _, _, err := death.Review(f, f.EndMs+60000, config(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || ds[0].Player.ID != fbP(2).ID || ds[0].Cause != model.CauseLostBoss {
		t.Fatalf("fixture must be P2's tank-lost-boss death: %+v", ds)
	}
	fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", 0)
	fbWant(t, fbCounts(t, f, 2, true), "aggro_episodes", 0)
	fbWant(t, fbCounts(t, build(false), 1, true), "aggro_episodes", 1)
}

// A lost-boss death opens the killing boss unit's grace like a tank death:
// P2 dies at 10600 (tank lost the boss) and the boss turns to P1 at 11000
// with the tank not back on it, so P1 is not charged. Control: the boss
// swings the living tank P3 at 10800 first (the tank has it back), so P1's
// swing at 11000 is charged.
func TestAggroLostBossOpensGrace(t *testing.T) {
	boss := fbBoss(fbGharalis)
	for _, tc := range []struct {
		name string
		back []model.Event
		want int64
	}{
		{"boss turns to P1 after the lost-boss death", nil, 0},
		{"control: the boss swings the living tank first", []model.Event{fbSwing(10800, boss, fbP(3))}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := []model.Event{fbHit(500, fbP(3), boss, 0, 500), fbHit(600, fbP(1), boss, 0, 500), fbHit(600, fbP(2), boss, 0, 500), fbSwing(1000, boss, fbP(3)),
				fbSwing(9000, boss, fbP(2)), fbSwing(10000, boss, fbP(2)), fbSwing(10500, boss, fbP(2)), fbDied(10600, fbP(2))}
			ev = append(append(ev, tc.back...), fbSwing(11000, boss, fbP(1)), fbSwing(11500, boss, fbP(1)))
			f := fbFight(fbGharalis, ev...)
			ds, _, _, err := death.Review(f, f.EndMs+60000, config(t))
			if err != nil {
				t.Fatal(err)
			}
			if len(ds) != 1 || ds[0].Player.ID != fbP(2).ID || ds[0].Cause != model.CauseLostBoss {
				t.Fatalf("fixture must be P2's tank-lost-boss death: %+v", ds)
			}
			fbWant(t, fbCounts(t, f, 1, true), "aggro_episodes", tc.want)
		})
	}
}
