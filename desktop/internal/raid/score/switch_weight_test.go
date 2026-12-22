package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D8 (second opinion #8b): an officer-disabled sub-measure leaves its part's
// weight base, so the part keeps its full influence; an enabled measure with
// no data keeps today's coverage.
func TestSwitchedOffMeasureLeavesWeightBase(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1), castBy(121000, a, majorManaPotion))
	c := manaConfig(t)
	c.Scoring.Healer.ManaOff = []string{"wasted_mana"}
	if m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, c), a); !m.Tenths.Present || m.Coverage != 100 {
		t.Fatalf("wasted mana off: mana part coverage %d, want 100: %+v", m.Coverage, m)
	}

	u := utilityFight("PRIEST", "PRIEST")
	h, dps := u.Players[0], u.Players[2]
	boss := model.Actor{ID: u.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		u.Events = append(u.Events, debuffOn(at, boss, dps, rotAura), curedBy(at+500, h, dps, 528, rotAura))
	}
	uc := config(t)
	on := utilityPart(t, score.Score([]model.Fight{u}, nil, nil, uc), h)
	uc.Scoring.Healer.UtilityOff = []string{"mana", "battle_rez"}
	off := utilityPart(t, score.Score([]model.Fight{u}, nil, nil, uc), h)
	if !on.Tenths.Present || on.Coverage >= 100 {
		t.Fatalf("enabled measures with no opportunity keep today's coverage: %+v", on)
	}
	if !off.Tenths.Present || off.Coverage != 100 || off.Tenths.V != on.Tenths.V {
		t.Fatalf("mana and battle rez off: utility coverage %d (want 100), tenths %v vs %v", off.Coverage, off.Tenths, on.Tenths)
	}
}
