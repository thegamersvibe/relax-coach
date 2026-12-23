package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D13 (plan section 4, second opinion notes): one debuff application gives
// at most one dispel credit across all healers; the first removal in log
// order owns it. Two priests remove doses of the same stacked application.
func TestUtilityDispelOneCreditAcrossHealers(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, b, dps := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		f.Events = append(f.Events, debuffOn(at, boss, dps, rotAura), curedBy(at+500, b, dps, 528, rotAura), curedBy(at+600, a, dps, 528, rotAura))
	}
	ns := score.Score([]model.Fight{f}, nil, nil, config(t))
	if got := utilityPart(t, ns, b).Evidence.Counts["dispels_done"]; got != 6 {
		t.Fatalf("the first remover owns each application: b %d, want 6", got)
	}
	if got := utilityPart(t, ns, a).Evidence.Counts["dispels_done"]; got != 0 {
		t.Fatalf("a later removal of an owned application credited a: %d", got)
	}
}
