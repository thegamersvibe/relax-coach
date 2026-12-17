package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Exercise the actual actor resolver before projecting a browse row; hand-built
// Owners/Unowned maps would conceal an NPC summon misclassified upstream.
func summonInput(t *testing.T, events []model.Event) (Input, cfg.Config) {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	start, end := mt.Encounter(model.Encounter{ID: 42, Name: "Practice Sentinel", InstanceID: model.Some(99), Difficulty: 1, GroupSize: 10, Success: model.Some(1), FightMs: model.Some(60000)}, 10000, 70000)
	es := append([]model.Event{start}, events...)
	es = append(es, end)
	p := c.Scoring.Fights
	r, err := fights.Build(es, fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, ReentryGapMs: p.ReentryGapMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup(), DetailsFor: func(model.Fight) bool { return true }})
	if err != nil || len(r.Runs) != 1 || len(r.Runs[0].Fights) != 1 {
		t.Fatalf("synthetic segmentation: %v", err)
	}
	run := r.Runs[0]
	in := Input{Config: c.Snapshot(), Result: result.Input{Kind: run.Kind, ConfigVersion: c.Scoring.Version, InstanceID: model.Some(run.InstanceID), Fights: run.Fights, Roster: run.Roster}, Engine: "test-engine", DeathWindowMs: c.Scoring.Death.WindowMs}
	return in, *c
}

func summon(at int64, src, dst model.Actor) model.Event {
	return model.Event{TimeMs: at, Kind: model.Summon, Src: src, Dst: dst}
}

func TestSummonNPCEnemy(t *testing.T) {
	p := mt.Player("Sample-One")
	p.Flags = 1
	npc, add := mt.Creature("Practice Summoner", 41), mt.Creature("Practice Add", 42)
	in, _ := summonInput(t, []model.Event{
		summon(11000, npc, add),
		mt.At(12000).Src(p).Dst(add).Damage(100, -1).Build(),
		mt.At(13000).Src(add).Dst(p).Damage(17, -1).Build(),
	})
	f := in.Result.Fights[0]
	if len(f.Owners) != 0 || len(f.Unowned) != 0 {
		t.Errorf("NPC summon is not a pet: owners=%v unowned=%v", f.Owners, f.Unowned)
	}
	_, slice := parsedFight(t, in)
	rows := slice["players"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["player"] == nil {
		t.Errorf("NPC summon created a null player row: %v", rows)
	}
	enemies := slice["enemies"].([]any)
	if len(enemies) != 1 || enemies[0].(map[string]any)["name"] != add.Name || enemies[0].(map[string]any)["damageDone"] != float64(17) || enemies[0].(map[string]any)["damageTaken"] != float64(100) {
		t.Errorf("NPC summon lacks enemy totals: %v", enemies)
	}
}

func TestSummonPlayerChain(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(map[bool]string{false: "inOrder", true: "lateRoot"}[late], func(t *testing.T) {
			p := mt.Player("Sample-One")
			p.Flags = 1
			first, second := mt.Creature("Practice First Guardian", 43), mt.Creature("Practice Second Guardian", 44)
			enemy := mt.Creature("Practice Enemy", 45)
			es := []model.Event{summon(11000, p, first), summon(12000, first, second)}
			if late {
				es = []model.Event{summon(11000, first, second), summon(12000, p, first)}
			}
			es = append(es, mt.At(13000).Src(first).Dst(enemy).Damage(17, -1).Build(), mt.At(14000).Src(second).Dst(enemy).Damage(23, -1).Build())
			in, _ := summonInput(t, es)
			f := in.Result.Fights[0]
			if len(f.Owners) != 2 || f.Owners[first.ID] != p.ID || f.Owners[second.ID] != p.ID || len(f.Unowned) != 0 {
				t.Fatalf("player-rooted chain not resolved: owners=%v unowned=%v", f.Owners, f.Unowned)
			}
			_, slice := parsedFight(t, in)
			rows := slice["players"].([]any)
			if len(rows) != 1 || rows[0].(map[string]any)["player"] == nil || rows[0].(map[string]any)["damage"] != float64(40) {
				t.Fatalf("guardian chain not folded into player: %v", rows)
			}
			if enemies := slice["enemies"].([]any); len(enemies) != 1 || enemies[0].(map[string]any)["name"] != enemy.Name {
				t.Fatalf("guardians counted as enemies: %v", enemies)
			}
		})
	}
}

// An unowned pet or guardian (type bits, no player owner) stays in Unowned.
// Its credit follows its side (rules.go friendlySide): a Pet- GUID, or a
// creature with 0x10 on every event, is friendly and keeps the null
// (unknown-owner) row; a creature whose flags lack 0x10 (here no reaction bits
// at all) is an enemy in the fight, credited to nobody, with an enemy row.
func TestSummonUnknownPets(t *testing.T) {
	for _, flag := range []uint32{0, 0x1010, 0x2010, 0x1000, 0x2000} {
		p := mt.Player("Sample-One")
		p.Flags = 1
		pet := mt.Creature("Practice Unknown Guardian", 43)
		pet.Flags = flag
		if flag == 0 {
			pet = mt.Pet("Practice Unknown Pet", p)
			pet.OwnerID = ""
		}
		friendly := flag == 0 || flag&0x10 != 0
		enemy := mt.Creature("Practice Enemy", 45)
		in, _ := summonInput(t, []model.Event{
			mt.At(11000).Src(p).Dst(enemy).Damage(100, -1).Build(),
			mt.At(12000).Src(pet).Dst(enemy).Damage(17, -1).Build(),
		})
		if f := in.Result.Fights[0]; len(f.Owners) != 0 || !reflect.DeepEqual(f.Unowned, []string{pet.ID}) {
			t.Fatalf("unknown pet disappeared: flags=%x owners=%v unowned=%v", flag, f.Owners, f.Unowned)
		}
		_, slice := parsedFight(t, in)
		rows := slice["players"].([]any)
		if friendly && (len(rows) != 2 || rows[1].(map[string]any)["player"] != nil || rows[1].(map[string]any)["damage"] != float64(17)) {
			t.Fatalf("unknown pet has no null row: flags=%x rows=%v", flag, rows)
		}
		if !friendly && (len(rows) != 1 || rows[0].(map[string]any)["damage"] != float64(100) || enemyRow(t, slice, pet.Name)["damageDone"] != float64(17)) {
			t.Fatalf("enemy-side unowned creature credited or not an enemy row: flags=%x rows=%v enemies=%v", flag, rows, slice["enemies"])
		}
	}
}

func TestSummonNPCBossDeathSource(t *testing.T) {
	tank, victim, other := mt.Player("Sample-Tank"), mt.Player("Sample-Victim"), mt.Player("Sample-Other")
	tank.Flags, victim.Flags, other.Flags = 1, 2, 4
	mount, boss := mt.Creature("Practice Mount", 41), mt.Creature("Practice Sentinel", 42)
	boss.Flags = 0x40
	opening := mt.At(12000).Src(tank).Dst(boss).Damage(100, -1).Build()
	opening.InfoUnit, opening.HPMax = boss.ID, model.Some(10000)
	in, c := summonInput(t, []model.Event{
		summon(11000, mount, boss), opening,
		{TimeMs: 12001, Kind: model.CastSuccess, Src: tank, SpellID: 20569}, // a warrior: the boss melee share decides
		mt.At(13000).Src(boss).Dst(tank).Damage(10, -1).Landed().Build(),
		mt.At(14000).Src(victim).Dst(boss).Damage(10, -1).Build(),
		mt.At(15000).Src(other).Dst(boss).Damage(10, -1).Build(),
		mt.At(65000).Src(boss).Dst(tank).Spell(81, "Practice Burst").Damage(20, -1).Build(),
		mt.At(65001).Src(boss).Dst(victim).Spell(81, "Practice Burst").Damage(20, -1).Build(),
		mt.At(65002).Src(boss).Dst(other).Spell(81, "Practice Burst").Damage(20, -1).Build(),
		mt.At(65003).Dst(victim).Died(0).Build(),
	})
	f := in.Result.Fights[0]
	if !reflect.DeepEqual(f.BossUnits, []string{boss.ID}) || f.Roles[tank.ID] != "tank" || f.Roles[victim.ID] != "dps" {
		t.Fatalf("summoned boss lost selection or tank evidence: bosses=%v roles=%v", f.BossUnits, f.Roles)
	}
	deaths, _, excluded, err := death.Review(f, 70000, c)
	if err != nil || excluded != 0 || len(deaths) != 1 {
		t.Fatalf("death review: %v excluded=%d deaths=%d", err, excluded, len(deaths))
	}
	if d := deaths[0]; d.Cause != model.CauseUnavoidable || d.OwnerKind != model.OwnerNobody {
		t.Fatalf("NPC-summoned boss rejected as raid-wide source: cause=%s owner=%s", d.Cause, d.OwnerKind)
	}
}
