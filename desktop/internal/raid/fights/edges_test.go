package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"math"
	"testing"
)

// A run no zone line names keeps its first pull's map; a pull on another map
// opens its own run (#162).
func TestRunKeepsFirstInferredInstance(t *testing.T) {
	es := boss(7, 1000)
	next := boss(8, 100000)
	next[0].Enc.InstanceID = model.Some(99)
	runs := build(t, append(es, next...), params()).Runs
	if len(runs) != 2 || runs[0].InstanceID != 42 || runs[0].Kind != model.RunDungeon || runs[1].InstanceID != 99 || len(runs[0].Fights) != 1 || len(runs[1].Fights) != 1 {
		t.Fatalf("runs=%+v; want map 42's boss, then map 99's", runs)
	}
	// A later pull on the same map stays in the run and doesn't change its
	// difficulty: trash after it still carries the first pull's.
	again := boss(8, 100000)
	again[0].Enc.Difficulty = 0
	trash := modeltest.At(200000).Src(giant).Dst(bram).Damage(10, -1).Landed().Build()
	run := only(t, build(t, append(append(boss(7, 1000), again...), trash), params()))
	if n := len(run.Fights); n != 3 || run.Fights[2].Boss || run.Fights[2].DifficultyID != 2 {
		t.Fatalf("fights=%+v; want two bosses, then trash at the first pull's difficulty 2", run.Fights)
	}
}
func TestOwnerIncomingIsNotPlayerIncoming(t *testing.T) {
	pet := modeltest.Pet("Invented Ward", alia)
	es := boss(7, 1000)
	additions := []model.Event{modeltest.At(1010).Src(giant).Dst(pet).Damage(25, -1).Landed().Build(), modeltest.At(1020).Src(bram).Dst(pet).Heal(15, 0).Build()}
	es = append(es[:4], append(additions, es[4:]...)...)
	d := only(t, build(t, es, params())).Details[0]
	if d.Timelines[alia.ID].DamageTaken != 0 || d.Timelines[alia.ID].HealingReceived != 0 {
		t.Fatal("pet incoming charged to player")
	}
}
func TestRoleStrictnessAndMissingDuration(t *testing.T) {
	es := boss(7, 1000)
	es[4].Enc.FightMs = model.Opt{}
	es[3].InfoUnit, es[3].HPMax = giant.ID, model.Some(900)
	es = append(es[:4], modeltest.At(1009).Src(giant).Dst(bram).Damage(10, -1).Landed().Build(), modeltest.At(1010).Src(alia).Dst(bram).Heal(100, 0).Build(), es[4])
	p := params()
	r := only(t, build(t, es, p))
	if r.Fights[0].Roles[alia.ID] != "dps" || r.Details[0].LowConfidence || r.Fights[0].DurationMs.Present {
		t.Fatal("unknown duration or strict equality")
	}
	p.HealerStrictlyGreater = false
	if only(t, build(t, es, p)).Fights[0].Roles[alia.ID] != "healer" {
		t.Fatal("strictness ignored")
	}
}
func TestInvalidParamsRejected(t *testing.T) {
	for _, mutate := range []func(*Params){func(p *Params) { p.PullGapMs = -1 }, func(p *Params) { p.TailMs = -1 }, func(p *Params) { p.TankMinMeleeDamageShare = math.NaN() }, func(p *Params) { p.TankMinUnitHoldSwings = 0 }, func(p *Params) { p.TankMinBossSwingShare = 0 }, func(p *Params) { p.TankMinTopRatio = 1.5 }, func(p *Params) { p.HealerMinHealingDamageRatio = -1 }, func(p *Params) { p.BossUnitSelection = "guessed" }, func(p *Params) { p.InstanceKind = nil }} {
		p := params()
		mutate(&p)
		if _, err := Build(nil, p); err == nil {
			t.Error("invalid config accepted")
		}
	}
}
func TestOrphanEndUnknownProgressAndEmptyStream(t *testing.T) {
	es := boss(7, 1000)
	r := only(t, build(t, es[4:], params()))
	if !r.Fights[0].Partial || r.Fights[0].ID != "start:1" || r.Details[0].RemainingHP.Present {
		t.Fatal("missing evidence invented")
	}
	if len(build(t, nil, params()).Runs) != 0 {
		t.Fatal("empty run invented")
	}
}
