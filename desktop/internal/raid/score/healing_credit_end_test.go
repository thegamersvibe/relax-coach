package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Healing stops when combat ends, not at a boss death (owner ruling, scoring
// 1.7.0). A boss fight's healing credit ends at its ENCOUNTER_END line (the
// fight's own end when the log has none); a trash fight's at its own end. A
// heal or absorb row after that time is not credited, a row exactly at it is,
// and the retained tail after ENCOUNTER_END credits nothing. Damage keeps its
// own window (the death line for the external comparison).

// creditFight is a kill of encounter 3062 from 100000 to its ENCOUNTER_END at
// 160000: p (PRIEST.holy) is measured against the external hps cell, q is a
// role healer (low-health measure) and target (WARRIOR.fury) is the external
// dps control. The target is below the low-health cutoff for the whole fight.
func creditFight() (f model.Fight, p, q, target, boss model.Actor) {
	f = fixture("healer", "healer", "dps")
	f.EncounterID = 3062
	p, q, target = f.Players[0], f.Players[1], f.Players[2]
	boss = mt.Creature("Training Colossus", 42)
	f.Specs = map[string]string{p.ID: "PRIEST.holy", target.ID: "WARRIOR.fury"}
	f.Events = append(f.Events,
		model.Event{TimeMs: 100500, InfoUnit: target.ID, HP: model.Some(10), HPMax: model.Some(100)},
		mt.At(120000).Src(p).Dst(target).Heal(300, 0).Build(),
		mt.At(120000).Src(q).Dst(target).Heal(300, 0).Build(),
		mt.At(120000).Src(target).Dst(boss).Damage(1000, 0).Build(),
	)
	return f, p, q, target, boss
}

type healCredit struct {
	role                                 int64 // q: low_health_effective (heals and absorbs)
	external, externalMs, externalShield int64 // p: compared_total, compared_ms, compared_absorbs_excluded
	damage, damageMs                     int64 // target: compared_total, compared_ms (damage must not move)
}

func healCredits(t *testing.T, f model.Fight, p, q, target model.Actor, c cfg.Config) healCredit {
	t.Helper()
	var got healCredit
	for _, n := range absorbEvidenceScore([]model.Fight{f}, c) {
		if len(n.Fights) == 0 {
			continue
		}
		counts := part(t, n, "output").Evidence.Counts
		switch n.PlayerID {
		case p.ID:
			got.external, got.externalMs, got.externalShield = counts["compared_total"], counts["compared_ms"], counts["compared_absorbs_excluded"]
		case q.ID:
			got.role = counts["low_health_effective"]
		case target.ID:
			got.damage, got.damageMs = counts["compared_total"], counts["compared_ms"]
		}
	}
	return got
}

func TestHealingCreditSingleBossDiesHealingBeforeEncounterEnd(t *testing.T) {
	c := foreverConfig(t)
	f, p, q, target, boss := creditFight()
	f.Events = append(f.Events,
		mt.At(150000).Dst(boss).Died(0).Build(),
		mt.At(155000).Src(p).Dst(target).Heal(700, 0).Build(),
		mt.At(155000).Src(q).Dst(target).Heal(500, 0).Build(),
		mt.At(155000).Src(target).Dst(mt.Creature("Training Add", 45)).Damage(900, 0).Build(),
	)
	got := healCredits(t, f, p, q, target, c)
	if got.external != 1000 || got.externalMs != 60000 {
		t.Fatalf("healing after the boss death and before ENCOUNTER_END must be credited over the combat window: external %d over %d ms, want 1000 over 60000", got.external, got.externalMs)
	}
	if got.role != 800 {
		t.Fatalf("role healer credit %d, want 800", got.role)
	}
	if got.damage != 7000 || got.damageMs != 50000 {
		t.Fatalf("damage must keep the death-line window: %d over %d ms, want 7000 over 50000", got.damage, got.damageMs)
	}
}

func TestHealingCreditAfterEncounterEndNotCredited(t *testing.T) {
	c := foreverConfig(t)
	f, p, q, target, boss := creditFight()
	f.Events = append(f.Events,
		mt.At(150000).Dst(boss).Died(0).Build(),
		mt.At(160500).Src(p).Dst(target).Heal(800, 0).Build(),
		mt.At(161000).Src(q).Dst(target).Heal(900, 0).Build(),
		mt.At(162000).Src(boss).Dst(target).Absorb(q, 17, 400).Build(),
	)
	// A hand-built fight's EndMs can lie past the END line (the last retained
	// row); the ENCOUNTER_END line still ends the credit.
	f.EndMs = 162000
	if end := score.HealingCreditEndMs(f); end != 160000 {
		t.Fatalf("credit end %d, want the ENCOUNTER_END line at 160000", end)
	}
	got := healCredits(t, f, p, q, target, c)
	if got.role != 300 || got.external != 300 {
		t.Fatalf("healing after ENCOUNTER_END credited: role %d external %d, want 300 and 300", got.role, got.external)
	}
}

func TestHealingCreditRowExactlyAtEndCredited(t *testing.T) {
	c := foreverConfig(t)
	f, p, q, target, boss := creditFight()
	f.Events = append(f.Events,
		mt.At(150000).Dst(boss).Died(0).Build(),
		mt.At(160000).Src(p).Dst(target).Heal(400, 0).Build(),
		mt.At(160000).Src(q).Dst(target).Heal(400, 0).Build(),
		mt.At(160001).Src(p).Dst(target).Heal(50, 0).Build(),
		mt.At(160001).Src(q).Dst(target).Heal(50, 0).Build(),
	)
	got := healCredits(t, f, p, q, target, c)
	if got.role != 700 || got.external != 700 {
		t.Fatalf("a row at the end is credited, one a millisecond later is not: role %d external %d, want 700 and 700", got.role, got.external)
	}
}

func TestHealingCreditMultiBossEncounterUntilEncounterEnd(t *testing.T) {
	c := foreverConfig(t)
	f, p, q, target, boss := creditFight()
	twin := mt.Creature("Training Twin", 50)
	f.BossUnits = append(f.BossUnits, twin.ID)
	f.Events = append(f.Events,
		mt.At(130000).Dst(boss).Died(0).Build(), // the mapped boss dies first
		mt.At(140000).Src(p).Dst(target).Heal(600, 0).Build(),
		mt.At(140000).Src(q).Dst(target).Heal(600, 0).Build(),
		mt.At(150000).Dst(twin).Died(0).Build(),
		mt.At(155000).Src(p).Dst(target).Heal(200, 0).Build(),
		mt.At(155000).Src(q).Dst(target).Heal(200, 0).Build(),
	)
	got := healCredits(t, f, p, q, target, c)
	if got.external != 1100 || got.externalMs != 60000 || got.role != 1100 {
		t.Fatalf("multi-boss healing must count until ENCOUNTER_END: external %d over %d ms, role %d, want 1100 over 60000 and 1100", got.external, got.externalMs, got.role)
	}
	if got.damageMs != 30000 {
		t.Fatalf("damage still ends at the mapped boss's death line: %d ms, want 30000", got.damageMs)
	}
}

// A boss fight whose log has no ENCOUNTER_END ends where the fight ends.
func TestHealingCreditMissingEncounterEndUsesFightEnd(t *testing.T) {
	c := config(t)
	fp := c.Scoring.Fights
	p := fights.Params{PullGapMs: fp.PullGapMs, TailMs: fp.TailMs, ReentryGapMs: fp.ReentryGapMs,
		TankMinMeleeDamageShare: fp.TankMinMeleeDamageShare, TankMinUnitHoldSwings: fp.TankMinUnitHoldSwings, TankMinBossSwingShare: fp.TankMinBossSwingShare, TankMinTopRatio: fp.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: fp.HealerRequiresNotTank,
		HealerMinHealingDamageRatio: fp.HealerMinHealingDamageRatio, HealerStrictlyGreater: fp.HealerStrictlyGreater,
		BossUnitSelection: fp.BossUnitSelection, InstanceKind: c.InstanceKind, DetailsFor: func(model.Fight) bool { return true }}
	a, b := mt.Player("Invented Mender"), mt.Player("Invented Striker")
	npc := mt.Creature("Invented Colossus", 81)
	npc.Flags = 0x40
	start, _ := mt.Encounter(model.Encounter{ID: 7, InstanceID: model.Some(329), GroupSize: 10}, 1000, 0)
	r, err := fights.Build([]model.Event{start,
		mt.At(2000).Src(b).Dst(npc).Damage(100, -1).Build(),
		mt.At(3000).Src(a).Dst(b).Heal(50, 0).Build(),
		mt.At(4000).Src(a).Dst(b).Heal(60, 0).Build(),
	}, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Runs) != 1 || len(r.Runs[0].Fights) != 1 || !r.Runs[0].Fights[0].Boss {
		t.Fatal("fixture lost its boss fight")
	}
	f := r.Runs[0].Fights[0]
	if f.EndMs != 4000 || score.HealingCreditEndMs(f) != 4000 {
		t.Fatalf("without ENCOUNTER_END the credit ends at the fight end: EndMs %d credit end %d, want 4000", f.EndMs, score.HealingCreditEndMs(f))
	}
	// A boss fight whose ENCOUNTER_END line belongs to no retained row falls
	// back to EndMs as well, never to an earlier or later row.
	f.EndMs = 3500
	if got := score.HealingCreditEndMs(f); got != 3500 {
		t.Fatalf("credit end %d, want EndMs 3500", got)
	}
}

func TestHealingCreditWipeEndsAtEncounterEnd(t *testing.T) {
	c := config(t)
	f, p, q, target, boss := creditFight()
	f.Success = model.Some(0)
	f.Events = append(f.Events,
		mt.At(150000).Dst(p).Died(0).Build(),
		mt.At(159000).Src(q).Dst(target).Heal(250, 0).Build(),
		mt.At(161000).Src(q).Dst(target).Heal(900, 0).Build(), // retained tail
		mt.At(161500).Src(boss).Dst(target).Absorb(q, 17, 75).Build(),
	)
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), q)
	if got := part(t, n, "output").Evidence.Counts["low_health_effective"]; got != 550 {
		t.Fatalf("wipe credit %d, want 550 (the tail after ENCOUNTER_END dropped)", got)
	}
}

// Trash ends at the fight's own end: a heal after it (the next wave's
// healing, logged after the last hostile death) credits nothing to this fight.
func TestHealingCreditTrashAfterLastHostileDeathNotCredited(t *testing.T) {
	c := config(t)
	f, _, q, target, _ := creditFight()
	add := mt.Creature("Training Add", 45)
	f.Boss, f.EncounterID, f.Success, f.DurationMs, f.BossUnits = false, 0, model.Opt{}, model.Opt{}, nil
	events := []model.Event{}
	for _, e := range f.Events {
		if e.Kind != model.EncounterStart && e.Kind != model.EncounterEnd {
			events = append(events, e)
		}
	}
	f.Events = append(events,
		mt.At(140000).Src(q).Dst(target).Heal(100, 0).Build(),
		mt.At(150000).Dst(add).Died(0).Build(), // last hostile death = the fight's end
		mt.At(150001).Src(q).Dst(target).Heal(900, 0).Build(),
		mt.At(152000).Src(add).Dst(target).Absorb(q, 17, 80).Build(),
	)
	f.EndMs = 150000
	if got := score.HealingCreditEndMs(f); got != 150000 {
		t.Fatalf("trash credit end %d, want the fight end 150000", got)
	}
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), q)
	if got := part(t, n, "output").Evidence.Counts["low_health_effective"]; got != 400 {
		t.Fatalf("trash credit %d, want 400", got)
	}
}

// Shield absorbs follow the healing window exactly: in the role measure
// (credited to the caster) and in the external comparison's evidence.
func TestHealingCreditAbsorbsSameAsHealing(t *testing.T) {
	c := foreverConfig(t)
	f, p, q, target, boss := creditFight()
	f.Events = append(f.Events,
		mt.At(150000).Dst(boss).Died(0).Build(),
		mt.At(155000).Src(boss).Dst(target).Absorb(p, 17, 70).Build(),
		mt.At(155000).Src(boss).Dst(target).Absorb(q, 17, 30).Build(),
		mt.At(160000).Src(boss).Dst(target).Absorb(q, 17, 5).Build(),
		mt.At(160001).Src(boss).Dst(target).Absorb(p, 17, 1000).Build(),
		mt.At(160001).Src(boss).Dst(target).Absorb(q, 17, 1000).Build(),
	)
	got := healCredits(t, f, p, q, target, c)
	if got.externalShield != 70 || got.external != 300 {
		t.Fatalf("external absorb evidence %d (total %d), want 70 (and 300)", got.externalShield, got.external)
	}
	if got.role != 335 {
		t.Fatalf("role credit with absorbs %d, want 335", got.role)
	}
}

// The 2.5 s tail fights.Build keeps after ENCOUNTER_END (for deaths and the
// span) no longer credits healing, on a kill and on a wipe.
func TestHealingCreditOldTailNoLongerCredits(t *testing.T) {
	c := config(t)
	fp := c.Scoring.Fights
	if fp.TailMs != 2500 {
		t.Fatalf("premise: the shipped tail is 2500 ms, got %d", fp.TailMs)
	}
	params := fights.Params{PullGapMs: fp.PullGapMs, TailMs: fp.TailMs, ReentryGapMs: fp.ReentryGapMs,
		TankMinMeleeDamageShare: fp.TankMinMeleeDamageShare, TankMinUnitHoldSwings: fp.TankMinUnitHoldSwings, TankMinBossSwingShare: fp.TankMinBossSwingShare, TankMinTopRatio: fp.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: fp.HealerRequiresNotTank,
		HealerMinHealingDamageRatio: fp.HealerMinHealingDamageRatio, HealerStrictlyGreater: fp.HealerStrictlyGreater,
		BossUnitSelection: fp.BossUnitSelection, InstanceKind: c.InstanceKind, DetailsFor: func(model.Fight) bool { return true }}
	h1, h2, d := mt.Player("Invented Mender"), mt.Player("Invented Binder"), mt.Player("Invented Striker")
	boss := mt.Creature("Invented Colossus", 81)
	boss.Flags = 0x40
	for _, success := range []int64{1, 0} {
		start, end := mt.Encounter(model.Encounter{ID: 7, InstanceID: model.Some(329), GroupSize: 10, FightMs: model.Some(60000), Success: model.Some(success)}, 1000, 61000)
		low := model.Event{TimeMs: 1500, InfoUnit: d.ID, HP: model.Some(10), HPMax: model.Some(100)}
		es := []model.Event{start, low}
		for _, a := range []model.Actor{h1, h2, d} {
			es = append(es, mt.At(2000).Src(a).Dst(boss).Damage(10, -1).Build(), model.Event{TimeMs: 2000, Kind: model.CastSuccess, Src: a})
		}
		es = append(es,
			mt.At(3000).Src(d).Dst(boss).Damage(5000, -1).Build(),
			mt.At(30000).Src(h1).Dst(d).Heal(400, 0).Build(),
			mt.At(30000).Src(h2).Dst(d).Heal(400, 0).Build(),
		)
		if success == 1 {
			es = append(es, mt.At(60000).Dst(boss).Died(0).Build())
		}
		es = append(es, end,
			mt.At(62000).Src(h1).Dst(d).Heal(700, 0).Build(),
			mt.At(63400).Src(h1).Dst(d).Heal(800, 0).Build(),
			mt.At(63400).Src(boss).Dst(d).Absorb(h1, 17, 90).Build(),
		)
		r, err := fights.Build(es, params)
		if err != nil {
			t.Fatal(err)
		}
		f := r.Runs[0].Fights[0]
		if !f.Boss || f.Events[len(f.Events)-1].TimeMs != 63400 || f.EndMs != 61000 {
			t.Fatalf("premise: the tail rows are retained in the boss fight (end %d)", f.EndMs)
		}
		f.Roles = map[string]string{h1.ID: "healer", h2.ID: "healer", d.ID: "dps"}
		n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), h1)
		if got := part(t, n, "output").Evidence.Counts["low_health_effective"]; got != 400 {
			t.Fatalf("success %d: tail credited, low-health credit %d, want 400", success, got)
		}
	}
}
