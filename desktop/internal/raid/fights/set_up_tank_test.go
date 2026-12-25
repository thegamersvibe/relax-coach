package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.14.0: a player set up as a tank is a tank on a boss pull, also
// when the boss never swings at him.

const setUpStance = 71

var setUpAdd, setUpBoss = hostile(modeltest.Creature("Invented Small Attendant", 82)), hostile(giant)

func hostile(a model.Actor) model.Actor {
	a.Flags = 0xa48
	return a
}

// setUpPull is a one-minute boss kill of a raid run (1000 to 61000). alia
// holds the boss, bram is the player under test and cato deals damage. bram
// has the given talents ("" for none in the log) and starts in a tank stance
// if stance is set; more are his extra events.
func setUpPull(t *testing.T, spec string, stance bool, more ...model.Event) model.Fight {
	t.Helper()
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: setUpBoss.Name, InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, Success: model.Some(1), FightMs: model.Some(60000)}, 1000, 61000)
	info := model.Combatant{PlayerID: bram.ID}
	if stance {
		info.Auras = []model.Aura{{CasterID: bram.ID, SpellID: setUpStance, Stacks: 1}}
	}
	es := []model.Event{start, modeltest.At(1000).Info(model.Combatant{PlayerID: alia.ID}).Build(), modeltest.At(1000).Info(info).Build(), modeltest.At(1000).Info(model.Combatant{PlayerID: cato.ID}).Build()}
	for _, a := range []model.Actor{alia, cato} {
		hit := modeltest.At(1100).Src(a).Dst(setUpBoss).Damage(100, -1).Build()
		hit.InfoUnit, hit.HPMax = setUpBoss.ID, model.Some(900000)
		es = append(es, hit)
	}
	for i := int64(0); i < 6; i++ {
		es = append(es, modeltest.At(1200+i).Src(setUpBoss).Dst(alia).Damage(100, -1).Landed().Build())
	}
	es = append(es, more...)
	slices.SortStableFunc(es, func(a, b model.Event) int { return int(a.TimeMs - b.TimeMs) })
	p := params()
	p.TankStanceMarkers = []int64{setUpStance}
	p.PrimaryTankSpecs = []string{"WARRIOR.protection"}
	p.TankCapableSpecs = []string{"WARRIOR.arms", "WARRIOR.protection"}
	p.TankCapableClasses = []string{"WARRIOR"}
	p.SpecFor = func(_ model.Fight, id string) string {
		return map[string]string{alia.ID: "WARRIOR.arms", bram.ID: spec}[id]
	}
	run := only(t, build(t, append(es, end), p))
	if run.Kind != model.RunRaid || len(run.Fights) != 1 || !run.Fights[0].Boss {
		t.Fatalf("fixture: kind %v, %d fights", run.Kind, len(run.Fights))
	}
	return run.Fights[0]
}

func bramHits() model.Event {
	return modeltest.At(1100).Src(bram).Dst(setUpBoss).Damage(100, -1).Build()
}

func addSwings(from int64, n int, dst model.Actor, amount int64) []model.Event {
	var es []model.Event
	for i := 0; i < n; i++ {
		es = append(es, modeltest.At(from+int64(i)*100).Src(setUpAdd).Dst(dst).Damage(amount, -1).Landed().Build())
	}
	return es
}

func wantSetUp(t *testing.T, f model.Fight, role string, addTank bool) {
	t.Helper()
	if f.Roles[bram.ID] != role || f.OffTanks[bram.ID] != addTank {
		t.Errorf("role %q add tank %v, want %q %v", f.Roles[bram.ID], f.OffTanks[bram.ID], role, addTank)
	}
	if f.Roles[alia.ID] != "tank" || f.OffTanks[alia.ID] || f.Roles[cato.ID] != "dps" {
		t.Errorf("the others changed: roles %v add tanks %v", f.Roles, f.OffTanks)
	}
}

func TestSetUpTankHoldsNoBoss(t *testing.T) {
	adds := addSwings(2000, 10, bram, 100)
	cast := modeltest.At(5000).Src(setUpBoss).Dst(bram).Spell(9001, "Invented Bolt").Damage(500, -1).Build()
	for _, tc := range []struct {
		name, spec string
		stance     bool
		more       []model.Event
		role       string
		addTank    bool
	}{
		{"holds only adds", "WARRIOR.protection", false, adds, "tank", true},
		{"holds a boss that only casts", "WARRIOR.protection", false, []model.Event{cast}, "tank", false},
		{"other talents, in stance", "WARRIOR.arms", true, adds, "tank", true},
		{"other talents, no stance", "WARRIOR.arms", false, adds, "dps", false},
		{"talents not in the log, in stance", "", true, []model.Event{cast}, "dps", false},
		{"a spec that never tanks, in stance", "MAGE.frost", true, adds, "dps", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantSetUp(t, setUpPull(t, tc.spec, tc.stance, append(tc.more, bramHits())...), tc.role, tc.addTank)
		})
	}
}

// 80% of the pull in stance is enough, just under is not; the pull ends for
// him at his first death.
func TestSetUpTankStanceShare(t *testing.T) {
	aura := func(at int64, kind model.Kind) model.Event {
		return modeltest.At(at).Src(bram).Dst(bram).Spell(setUpStance, "Invented Stance").Aura(kind, "BUFF").Build()
	}
	died := modeltest.At(11000).Dst(bram).Died(0).Build()
	for _, tc := range []struct {
		name   string
		stance bool
		more   []model.Event
		role   string
	}{
		{"80%", true, []model.Event{aura(49000, model.AuraRemoved)}, "tank"},
		{"just under 80%", true, []model.Event{aura(48999, model.AuraRemoved)}, "dps"},
		{"79%", true, []model.Event{aura(48400, model.AuraRemoved)}, "dps"},
		{"80% in two pieces", false, []model.Event{aura(3000, model.AuraApplied), aura(23000, model.AuraRemoved), aura(33000, model.AuraApplied)}, "tank"},
		{"80% up to an early death", true, []model.Event{aura(9000, model.AuraRemoved), died}, "tank"},
		{"under 80% up to an early death", true, []model.Event{aura(8999, model.AuraRemoved), died}, "dps"},
		{"stance only after his death", false, []model.Event{died, aura(12000, model.AuraApplied)}, "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantSetUp(t, setUpPull(t, "WARRIOR.arms", tc.stance, append(tc.more, bramHits())...), tc.role, false)
		})
	}
}

func TestSetUpHealerStaysHealer(t *testing.T) {
	f := setUpPull(t, "WARRIOR.protection", true, append(addSwings(2000, 10, bram, 100), modeltest.At(3000).Src(bram).Dst(alia).Heal(5000, 0).Build())...)
	wantSetUp(t, f, "healer", false)
}

// A tank who blocks and dodges loses little health: 4 of 11 swings and 7% of
// the health lost make him an add tank. 2 of 11 swings do not.
func TestSetUpTankAddShareBySwings(t *testing.T) {
	dodge := modeltest.At(2500).Src(setUpAdd).Dst(bram).Miss("DODGE").Sub(model.SubSwingMissed).Build()
	others := append(addSwings(3000, 7, cato, 100), bramHits())
	wantSetUp(t, setUpPull(t, "WARRIOR.protection", false, append(append(addSwings(2000, 3, bram, 17), dodge), others...)...), "tank", true)
	others = append(others, addSwings(4000, 2, cato, 100)...)
	wantSetUp(t, setUpPull(t, "WARRIOR.protection", false, append(append(addSwings(2000, 1, bram, 17), dodge), others...)...), "tank", false)
}
