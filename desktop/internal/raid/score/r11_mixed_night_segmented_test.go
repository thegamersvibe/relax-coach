package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// R11 end to end: zone 99 (unlisted, ten players: a raid by size) holds a
// raid boss and then a boss that reports the listed dungeon 329. Segmentation
// keeps one raid run and admits the second boss as a dungeon fight; the
// producers' NewNight(run.Kind) must still rank the night or give a reason.
func TestR11SegmentedMixedNightNeverSilent(t *testing.T) {
	c := config(t)
	players := fixture("tank", "dps", "dps", "dps", "dps", "dps").Players
	for i := range players {
		players[i].Flags = 0x514
	}
	es := []model.Event{{Kind: model.ZoneChange, TimeMs: 1000, Zone: &model.Zone{InstanceID: 99}}}
	for i, inst := range []int64{99, r11DungeonInstance} {
		at := int64(100000 + i*300000)
		boss := mt.Creature("Invented R11 Construct", int64(4100+i))
		boss.Flags = 0x40
		start, end := mt.Encounter(model.Encounter{ID: int64(4100 + i), Name: boss.Name, InstanceID: model.Some(inst), GroupSize: 10, Difficulty: 1, Success: model.Some(1), FightMs: model.Some(60000)}, at, at+60000)
		es = append(es, start)
		for j, p := range players {
			es = append(es, model.Event{TimeMs: at + 1000, Kind: model.CastSuccess, Src: p}, mt.At(at+2000+int64(j)).Src(p).Dst(boss).Damage(int64(5000+100*j), -1).Build())
		}
		hit := mt.At(at+3000).Src(boss).Dst(players[0]).Damage(20, -1).Landed().Build()
		hit.InfoUnit, hit.HP, hit.HPMax = players[0].ID, model.Some(20), model.Some(100)
		es = append(es, hit, model.Event{TimeMs: at + 3000, InfoUnit: boss.ID, HPMax: model.Some(10000)}, end)
	}
	es = append(es, model.Event{Kind: model.ZoneChange, TimeMs: 900000, Zone: &model.Zone{InstanceID: 0}})
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup(), DetailsFor: func(model.Fight) bool { return true }}
	built, err := fights.Build(es, params)
	if err != nil || len(built.Runs) != 1 {
		t.Fatalf("segmentation: runs=%d err=%v", len(built.Runs), err)
	}
	run := built.Runs[0]
	if run.Kind != model.RunRaid || len(run.Fights) != 2 {
		t.Fatalf("premise: run kind=%v fights=%d, want one raid run of two boss fights", run.Kind, len(run.Fights))
	}
	for i, want := range []model.RunKind{model.RunRaid, model.RunDungeon} {
		if f := run.Fights[i]; !f.Boss || r11Kind(t, f, c) != want {
			t.Fatalf("premise: fight %d boss=%v admission=%v, want boss %v", i, f.Boss, r11Kind(t, f, c), want)
		}
	}
	n := score.NewNight(run.Kind, run.Fights, nil, c)
	for _, f := range run.Fights {
		n.Fight(f, nil)
	}
	got := n.Result()
	if len(got) != len(players) {
		t.Fatalf("night players = %d, want %d", len(got), len(players))
	}
	r11NoSilence(t, got)
	ranked := 0
	for _, s := range got {
		if s.Rank.Present {
			ranked++
		}
	}
	if ranked == 0 {
		t.Fatal("segmented mixed night ranked nobody")
	}
}
