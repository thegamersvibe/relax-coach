package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestOutsidersCannotChangeDamageHealingOrActivityBaselines(t *testing.T) {
	c := config(t)
	players := fixture("tank", "tank", "dps", "dps", "healer", "healer").Players
	for i := range players {
		players[i].Flags = 0x514
	}
	boss := mt.Creature("Invented Baseline Construct", 987)
	start, end := mt.Encounter(model.Encounter{ID: 987, Name: boss.Name, InstanceID: model.Some(99), GroupSize: 10, Success: model.Some(1), FightMs: model.Some(60000)}, 100000, 160000)
	events := []model.Event{start}
	for i, p := range players {
		events = append(events, model.Event{TimeMs: 101000, Kind: model.CastSuccess, Src: p})
		if i < 4 {
			events = append(events, mt.At(102000).Src(p).Dst(boss).Damage(6000, -1).Build())
		}
	}
	for _, tank := range players[:2] {
		e := mt.At(103000).Src(boss).Dst(tank).Damage(20, -1).Landed().Build()
		e.InfoUnit, e.HP, e.HPMax = tank.ID, model.Some(20), model.Some(100)
		events = append(events, e)
	}
	events = append(events, model.Event{TimeMs: 103000, InfoUnit: boss.ID, HPMax: model.Some(10000)})
	for _, healer := range players[4:] {
		events = append(events, mt.At(104000).Src(healer).Dst(players[0]).Heal(200, 0).Build())
	}
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, DetailsFor: func(model.Fight) bool { return true }}
	build := func(es []model.Event) []model.NightScore {
		t.Helper()
		r, err := fights.Build(es, params)
		if err != nil || len(r.Runs) != 1 {
			t.Fatal("segmentation", err)
		}
		run := r.Runs[0]
		if len(run.Fights[0].Players) != 6 || len(run.Fights[0].Combatants) != 0 {
			t.Fatal("flags-only membership lost or outsider admitted")
		}
		ds, _, _, err := death.Review(run.Fights[0], run.EndMs, c)
		if err != nil || len(ds) != 0 {
			t.Fatal("outsider death entered review", err)
		}
		return score.Score(run.Fights, ds, nil, c)
	}
	clean := build(append(append([]model.Event{}, events...), end))
	if len(clean) != 6 {
		t.Fatal("baseline fixture lost members")
	}
	for _, n := range clean {
		for _, name := range []string{"output", "activity"} {
			evidence := part(t, n, name)
			if !evidence.Tenths.Present || evidence.Evidence.Counts["baseline_players"] != 2 {
				t.Fatalf("fixture did not measure %s with two peers", name)
			}
		}
	}
	outsider := mt.Player("InventedOutsideHealer-Example")
	attacker := mt.Player("InventedOutsideAttacker-Example")
	attacker.Flags = 0x518 // explicitly outside, not MINE/PARTY/RAID
	events = append(events, mt.At(105000).Src(outsider).Dst(players[0]).Heal(900000, 0).Build(), mt.At(105001).Src(attacker).Dst(boss).Damage(900000, -1).Build(), model.Event{TimeMs: 105002, Kind: model.CastSuccess, Src: attacker}, mt.At(105003).Dst(outsider).Died(0).Build(), end)
	if noisy := build(events); !reflect.DeepEqual(noisy, clean) {
		t.Fatal("outsider output changed a participant's score or baseline")
	}
}

func TestRaidNightScoresRequireBossParticipation(t *testing.T) {
	boss := fixture("dps", "dps")
	trash := fixture("dps", "dps", "dps")
	trash.ID, trash.Boss = "trash", false
	got := score.Score([]model.Fight{boss, trash}, nil, nil, config(t))
	if len(got) != 2 {
		t.Fatalf("night scores=%d; trash-only player must not receive a night score or rank", len(got))
	}
}
