package score_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"testing"
)

// A non-healer's removal can qualify an otherwise too-small sample or
// identify an otherwise unknown type. Neither should take away an existing
// lift from a different Utility measure.
func TestA06HealerOtherLift(t *testing.T) {
	for _, n := range []int{2, 5} {
		f := utilityFight("SHAMAN", "PRIEST")
		a, h, d := f.Players[0], f.Players[1], f.Players[2]
		f.Classes[d.ID] = "SHAMAN"
		f.Events = append(f.Events, manaAt(111000, h, 20), castBy(113000, a, 1325256), mt.At(114000).Src(h).Dst(d).Heal(6000, 0).Build())
		for j := range 15 {
			f.Events = append(f.Events, castBy(112000+int64(j)*2000, h, 900777))
		}
		for i := range n {
			at := int64(115000 + 1000*i)
			f.Events = append(f.Events, debuffOn(at, d, d, rotAura))
		}
		c := config(t)
		before := score.Score([]model.Fight{f}, nil, nil, c)
		if !utilityPart(t, before, a).Tenths.Present {
			t.Fatalf("need a mana lift: %+v", utilityPart(t, before, a))
		}
		f.Events = append(f.Events, debuffOn(130000, d, d, rotAura), curedBy(130100, d, d, 526, rotAura))
		after := score.Score([]model.Fight{f}, nil, nil, c)
		if bad := utilityOnlyAdds(after, before, a, h); len(bad) != 0 {
			t.Errorf("%d: %v", n, bad)
		}
	}
}

// A late replacement of tank mechanics must use the final fight for the
// add-only comparison, even with a configured cap between the two scores.
func TestA06FinalTankRow(t *testing.T) {
	c := w3Config(t)
	f := w3Pull("tank", 500, 50, 0)
	a, d := f.Players[0], f.Players[1]
	f.Roles[d.ID] = "tank"
	f.Classes = map[string]string{a.ID: "PALADIN"}
	for i := range 6 {
		at := int64(112000 + i*1000)
		f.Events = append(f.Events, debuffOn(at, d, d, rotAura), curedBy(at+50, a, d, 528, rotAura))
	}
	f.Events = append(f.Events, mt.At(115010).Src(d).Dst(model.Actor{ID: f.BossUnits[0]}).Damage(60000, -1).Build())
	off := utilityFullyOff(c)
	first := playerScore(t, w3Night(t, off, false, f), a).Fights[0].Tenths
	final := playerScore(t, w3Night(t, off, true, f), a).Fights[0].Tenths
	if !first.Present || !final.Present || final.V <= first.V {
		t.Fatalf("need increase %v -> %v", first, final)
	}
	c.Scoring.Healer.RoleDispelCap = float64(first.V) / 10
	if bad := utilityOnlyAdds(w3Night(t, c, true, f), w3Night(t, off, true, f), a); len(bad) != 0 {
		t.Fatalf("%v -> %v: %v", first, final, bad)
	}
}
