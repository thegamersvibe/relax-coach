package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.14.0: a melee unit is no add, and a listed add is never the boss.

var unitClaw = hostile(modeltest.Creature("Invented Claw", 91))

// unitPull is a one-minute boss kill of a raid run: alia holds the boss (six
// swings of 100), bram has tank talents, cato deals damage. more are the
// events under test.
func unitPull(t *testing.T, set func(*Params), more ...model.Event) model.Fight {
	t.Helper()
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: setUpBoss.Name, InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, Success: model.Some(1), FightMs: model.Some(60000)}, 1000, 61000)
	es := []model.Event{start}
	for _, a := range []model.Actor{alia, bram, cato} {
		es = append(es, modeltest.At(1000).Info(model.Combatant{PlayerID: a.ID}).Build())
	}
	for i := int64(0); i < 6; i++ {
		es = append(es, modeltest.At(1200+i).Src(setUpBoss).Dst(alia).Damage(100, -1).Landed().Build())
	}
	es = append(es, more...)
	slices.SortStableFunc(es, func(a, b model.Event) int { return int(a.TimeMs - b.TimeMs) })
	p := params()
	p.PrimaryTankSpecs = []string{"WARRIOR.protection"}
	p.TankCapableSpecs = []string{"WARRIOR.arms", "WARRIOR.protection"}
	p.TankCapableClasses = []string{"WARRIOR"}
	p.SpecFor = func(_ model.Fight, id string) string {
		return map[string]string{alia.ID: "WARRIOR.arms", bram.ID: "WARRIOR.protection"}[id]
	}
	set(&p)
	run := only(t, build(t, append(es, end), p))
	if run.Kind != model.RunRaid || len(run.Fights) != 1 || !run.Fights[0].Boss {
		t.Fatalf("fixture: kind %v, %d fights", run.Kind, len(run.Fights))
	}
	return run.Fights[0]
}

func unitHits(dst model.Actor, hpMax int64) []model.Event {
	var es []model.Event
	for _, a := range []model.Actor{alia, bram, cato} {
		e := modeltest.At(1100).Src(a).Dst(dst).Damage(100, -1).Build()
		e.InfoUnit, e.HPMax = dst.ID, model.Some(hpMax)
		es = append(es, e)
	}
	return es
}

func TestMeleeUnitIsNoAdd(t *testing.T) {
	swing := func(at int64, dst model.Actor, amount int64) model.Event {
		return modeltest.At(at).Src(unitClaw).Dst(dst).Damage(amount, -1).Landed().Build()
	}
	dodge := func(at int64) model.Event {
		return modeltest.At(at).Src(unitClaw).Dst(bram).Miss("DODGE").Sub(model.SubSwingMissed).Build()
	}
	swings, health := unitHits(setUpBoss, 900000), unitHits(setUpBoss, 900000)
	for i := int64(0); i < 8; i++ {
		swings = append(swings, swing(2000+i*100, alia, 100))
		health = append(health, swing(2000+i*100, alia, 100))
	}
	// 2 of 10 swings and no health; 1 of 10 swings and 22% of the health.
	swings = append(swings, dodge(3000), dodge(3100))
	health = append(health, swing(3000, bram, 250), swing(3100, alia, 100))
	for _, tc := range []struct {
		name string
		more []model.Event
	}{{"by swings", swings}, {"by health lost", health}} {
		for _, listed := range []bool{false, true} {
			f := unitPull(t, func(p *Params) {
				if listed {
					p.MeleeUnits = func(int64) []CreatureSelector { return []CreatureSelector{{ID: 91}} }
				}
			}, tc.more...)
			if f.Roles[bram.ID] != "tank" || f.OffTanks[bram.ID] == listed {
				t.Errorf("%s, melee unit %v: role %q add tank %v", tc.name, listed, f.Roles[bram.ID], f.OffTanks[bram.ID])
			}
		}
	}
}

func TestListedAddIsNeverTheBoss(t *testing.T) {
	listed := func(p *Params) {
		p.ListedAdds = func(int64) []CreatureSelector { return []CreatureSelector{{ID: 91}} }
	}
	add := unitHits(unitClaw, 900000)
	if f := unitPull(t, func(*Params) {}, add...); !slices.Equal(f.BossUnits, []string{unitClaw.ID}) {
		t.Fatalf("fixture: without a list the only unit hit is the boss, got %v", f.BossUnits)
	}
	if f := unitPull(t, listed, add...); len(f.BossUnits) != 0 {
		t.Errorf("only a listed add was hit: boss units %v, want none", f.BossUnits)
	}
	// The boss was hit too: he is picked, also with less health than the add.
	if f := unitPull(t, listed, append(add, unitHits(setUpBoss, 5000)...)...); !slices.Equal(f.BossUnits, []string{setUpBoss.ID}) {
		t.Errorf("boss units %v, want the boss", f.BossUnits)
	}
}
