package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// On a kill, absorbs stop when combat ends, like healing (scoring 1.7.0), not
// at the boss death line: a shield after the death line and before the fight
// end (20000) is credited; damage still stops at the death line.
func TestAbsorbsAfterDeathLineCreditedUntilCombatEnd(t *testing.T) {
	alia, cato := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Cato-Reed"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	warden := withFlags(mt.Creature("Practice Warden", 49), 0xa48)
	bare := mt.At(16300).Src(boss).Dst(alia).Absorb(cato, 17, 0).Build()
	bare.Amount = model.Opt{}
	f := sideFight("a", 10000, []model.Actor{alia, cato},
		mt.At(11000).Src(alia).Dst(boss).Damage(100, -1).Build(),
		mt.At(12000).Src(boss).Dst(alia).Absorb(cato, 17, 30).Build(),
		mt.At(15000).Dst(boss).Died(0).Build(),
		mt.At(16000).Src(alia).Dst(boss).Damage(50, -1).Build(),
		mt.At(16100).Src(boss).Dst(alia).Absorb(cato, 17, 70).Build(),
		mt.At(16200).Src(boss).Dst(alia).Absorb(warden, 20, 40).Build(),
		bare,
	)
	f.Success, f.BossUnits = model.Some(1), []string{boss.ID}
	if got := FightTimeMs(f); got == nil || *got != 5000 {
		t.Fatalf("premise: death line at 5000 ms, fight time %v", got)
	}
	in := sideInput(f)
	in.IncludeAbsorbs = true
	slice := sliceFor(t, in, f.ID)
	a, c := playerRow(t, in, slice, alia.ID), playerRow(t, in, slice, cato.ID)
	if a == nil || a["damage"] != float64(100) {
		t.Fatalf("premise: damage stops at the death line: %v", a)
	}
	if c == nil || c["absorbs"] != float64(100) {
		t.Fatalf("cato absorbs %v, want 100 (the 70 after the death line, before the end, counts)", c["absorbs"])
	}
	rows := c["abilities"].(map[string]any)["absorbs"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["hits"] != float64(2) || rows[0].(map[string]any)["max"] != float64(70) {
		t.Fatalf("absorb ability rows %v", rows)
	}
	if slice["unattributedAbsorbs"] != float64(40) || slice["skippedAbsorbs"] != float64(1) {
		t.Fatalf("before the end: unattributed %v skipped %v, want 40 and 1", slice["unattributedAbsorbs"], slice["skippedAbsorbs"])
	}
}
