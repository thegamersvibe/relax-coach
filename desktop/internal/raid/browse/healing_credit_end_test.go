package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Healing stops when combat ends (owner ruling, scoring 1.7.0): the pack's
// healing and absorb totals use the same credit end as the score
// (score.HealingCreditEndMs): a boss fight's ENCOUNTER_END line, else the
// fight's own end; trash ends at its own end. Damage and damage taken keep
// the death-line rule.

// creditInput is killInput with its ENCOUNTER_END line retained at 20000, as
// fights.Build keeps it, and EndMs set past it like a hand-built fight whose
// last row is in the tail.
func creditInput(t *testing.T, death, success int64, tail ...model.Event) (Input, model.Actor) {
	t.Helper()
	in, p := killInput(t, death, success)
	f := &in.Result.Fights[0]
	end := model.Event{TimeMs: 20000, Kind: model.EncounterEnd, Enc: &model.Encounter{ID: f.EncounterID, Success: model.Some(success), FightMs: model.Some(10000)}}
	f.Events = append(f.Events[:len(f.Events)-1:len(f.Events)-1], end)
	f.Events = append(f.Events, tail...)
	f.Events = append(f.Events, mt.At(21500).Dst(p).Died(0).Build())
	return in, p
}

func healingTotals(t *testing.T, in Input) (row, summary map[string]any, segment int64) {
	t.Helper()
	b, slice := parsedFight(t, in)
	f := in.Result.Fights[0]
	return rowsByPlayer(t, slice)[float64(0)], b["fights"].([]any)[0].(map[string]any), Segments(f)[0].Healing[f.Players[0].ID]
}

func TestHealingCreditSingleBossHealingBeforeEncounterEnd(t *testing.T) {
	in, _ := creditInput(t, 18000, 1)
	row, summary, seg := healingTotals(t, in)
	if row["healing"] != float64(55) || summary["healing"] != float64(55) || seg != 55 {
		t.Fatalf("healing after the boss death and before ENCOUNTER_END must count: row %v summary %v segment %d, want 55", row["healing"], summary["healing"], seg)
	}
	if row["damage"] != float64(111) || row["damageTaken"] != float64(60) || summary["damage"] != float64(111) {
		t.Fatalf("damage keeps the death line: %v %v %v", row["damage"], row["damageTaken"], summary["damage"])
	}
}

func TestHealingCreditAfterEncounterEndNotCredited(t *testing.T) {
	p := mt.Player("Cato-Reed")
	in, _ := creditInput(t, 18000, 1, mt.At(20500).Src(p).Dst(p).Heal(40, 0).Build())
	in.Result.Fights[0].EndMs = 21500
	row, summary, seg := healingTotals(t, in)
	if row["healing"] != float64(55) || summary["healing"] != float64(55) || seg != 55 {
		t.Fatalf("healing after ENCOUNTER_END counted: row %v summary %v segment %d, want 55", row["healing"], summary["healing"], seg)
	}
}

func TestHealingCreditRowExactlyAtEndCredited(t *testing.T) {
	p := mt.Player("Cato-Reed")
	in, _ := creditInput(t, 18000, 1, mt.At(20000).Src(p).Dst(p).Heal(7, 0).Build(), mt.At(20001).Src(p).Dst(p).Heal(9, 0).Build())
	row, _, seg := healingTotals(t, in)
	if row["healing"] != float64(62) || seg != 62 {
		t.Fatalf("a row at the end counts, one a millisecond later does not: row %v segment %d, want 62", row["healing"], seg)
	}
}

func TestHealingCreditMultiBossEncounterUntilEncounterEnd(t *testing.T) {
	in, p := creditInput(t, 18000, 1)
	f := &in.Result.Fights[0]
	twin := mt.Creature("Practice Twin", 46)
	f.BossUnits = append(f.BossUnits, twin.ID)
	n := len(f.Events)
	f.Events = append(append(append([]model.Event{}, f.Events[:n-2]...),
		mt.At(19000).Src(p).Dst(twin).Damage(70, -1).Build(),
		mt.At(19100).Dst(twin).Died(0).Build(),
		mt.At(19500).Src(p).Dst(p).Heal(11, 0).Build(),
	), f.Events[n-2:]...)
	if got := FightTimeMs(*f); got == nil || *got != 9100 {
		t.Fatalf("premise: the later death line ends the kill's damage at 9100, got %v", got)
	}
	row, _, seg := healingTotals(t, in)
	if row["healing"] != float64(66) || seg != 66 {
		t.Fatalf("multi-boss healing must count until ENCOUNTER_END: row %v segment %d, want 66", row["healing"], seg)
	}
	if row["damage"] != float64(1181) {
		t.Fatalf("damage keeps the last death line: %v", row["damage"])
	}
}

// laterFight appends a copy of the night's kill, 20 s later, as fight ":1" and
// returns the copy for the caller to reshape: the night keeps its complete
// boss fight, which a night needs.
func laterFight(in *Input) *model.Fight {
	f := in.Result.Fights[0]
	g := f
	g.ID, g.StartMs, g.EndMs = f.ID+":1", f.StartMs+20000, f.EndMs+20000
	g.Events = nil
	for _, e := range f.Events {
		e.TimeMs += 20000
		g.Events = append(g.Events, e)
	}
	in.Result.Fights = append(in.Result.Fights, g)
	return &in.Result.Fights[1]
}

func laterHealing(t *testing.T, in Input) (any, int64) {
	t.Helper()
	g := in.Result.Fights[1]
	row := rowsByPlayer(t, sliceFor(t, in, g.ID))[float64(0)]
	return row["healing"], Segments(g)[0].Healing[g.Players[0].ID]
}

func TestHealingCreditMissingEncounterEndUsesFightEnd(t *testing.T) {
	in, p := killInput(t, 18000, 1)
	g := laterFight(&in)
	g.Success, g.DurationMs, g.Partial = model.Opt{}, model.Opt{}, true
	n := len(g.Events)
	g.Events = append(append(append([]model.Event{}, g.Events[:n-1]...), mt.At(40500).Src(p).Dst(p).Heal(13, 0).Build()), g.Events[n-1])
	in.Result.Deaths = nil
	healing, seg := laterHealing(t, in)
	if healing != float64(55) || seg != 55 {
		t.Fatalf("without ENCOUNTER_END healing ends at the fight end: row %v segment %d, want 55", healing, seg)
	}
}

func TestHealingCreditWipeEndsAtEncounterEnd(t *testing.T) {
	p := mt.Player("Cato-Reed")
	in, _ := creditInput(t, 18000, 0, mt.At(20500).Src(p).Dst(p).Heal(40, 0).Build())
	row, _, seg := healingTotals(t, in)
	if row["healing"] != float64(55) || seg != 55 {
		t.Fatalf("wipe healing after ENCOUNTER_END counted: row %v segment %d, want 55", row["healing"], seg)
	}
	if row["damage"] != float64(1111) || row["damageTaken"] != float64(100) {
		t.Fatalf("a wipe's damage still counts the whole retained fight: %v %v", row["damage"], row["damageTaken"])
	}
}

func TestHealingCreditTrashAfterLastHostileDeathNotCredited(t *testing.T) {
	in, p := killInput(t, 18000, 1)
	g := laterFight(&in)
	g.Boss, g.EncounterID, g.Success, g.DurationMs, g.BossUnits = false, 0, model.Opt{}, model.Opt{}, nil
	n := len(g.Events)
	g.Events = append(append(append([]model.Event{}, g.Events[:n-1]...), mt.At(40500).Src(p).Dst(p).Heal(17, 0).Build()), g.Events[n-1])
	in.Result.Deaths = nil
	healing, seg := laterHealing(t, in)
	if healing != float64(55) || seg != 55 {
		t.Fatalf("trash healing after the fight end counted: row %v segment %d, want 55", healing, seg)
	}
}

func TestHealingCreditAbsorbsSameAsHealing(t *testing.T) {
	alia, cato := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Cato-Reed"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	f := sideFight("a", 10000, []model.Actor{alia, cato},
		mt.At(11000).Src(alia).Dst(boss).Damage(100, -1).Build(),
		mt.At(12000).Src(boss).Dst(alia).Absorb(cato, 17, 30).Build(),
		mt.At(15000).Dst(boss).Died(0).Build(),
		mt.At(16100).Src(boss).Dst(alia).Absorb(cato, 17, 70).Build(),  // after the death line, before the end
		mt.At(20000).Src(boss).Dst(alia).Absorb(cato, 17, 5).Build(),   // at the end
		mt.At(20001).Src(boss).Dst(alia).Absorb(cato, 17, 900).Build(), // after the end: dropped
		mt.At(20002).Src(boss).Dst(alia).Absorb(boss, 17, 800).Build(), // after the end: not unattributed either
	)
	f.Success, f.BossUnits = model.Some(1), []string{boss.ID}
	in := sideInput(f)
	in.IncludeAbsorbs = true
	slice := sliceFor(t, in, f.ID)
	c := playerRow(t, in, slice, cato.ID)
	if c == nil || c["absorbs"] != float64(105) {
		t.Fatalf("absorbs %v, want 105 (until the end, not the death line)", c["absorbs"])
	}
	if slice["unattributedAbsorbs"] != float64(0) || slice["skippedAbsorbs"] != float64(0) {
		t.Fatalf("after the end: unattributed %v skipped %v, want 0 and 0", slice["unattributedAbsorbs"], slice["skippedAbsorbs"])
	}
}

// fights.Build keeps a 2.5 s tail after ENCOUNTER_END (EndMs stays the END
// line); its healing and absorbs no longer count, on a kill or a wipe.
func TestHealingCreditOldTailNoLongerCredits(t *testing.T) {
	p := mt.Player("Cato-Reed")
	for _, success := range []int64{1, 0} {
		in, _ := creditInput(t, 18000, success,
			mt.At(21000).Src(p).Dst(p).Heal(600, 0).Build(),
			mt.At(22400).Src(p).Dst(p).Heal(700, 0).Build())
		if f := in.Result.Fights[0]; f.EndMs != 20000 {
			t.Fatalf("premise: EndMs is the END line, got %d", f.EndMs)
		}
		row, _, seg := healingTotals(t, in)
		if row["healing"] != float64(55) || seg != 55 {
			t.Fatalf("success %d: tail healing counted: row %v segment %d, want 55", success, row["healing"], seg)
		}
	}
}
