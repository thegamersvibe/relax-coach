package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A helper takes the first dose. Neither healer owes even a fraction of
// that application, and the second remover cannot claim it again.
func TestA06HealerClaim(t *testing.T) {
	for _, role := range []string{"dps", "tank"} {
		t.Run(role, func(t *testing.T) {
			c := config(t)
			f := fixture("healer", "healer", role, "dps")
			a, b, helper, d := f.Players[0], f.Players[1], f.Players[2], f.Players[3]
			f.Classes = map[string]string{a.ID: "PRIEST", b.ID: "PRIEST", helper.ID: "SHAMAN"}
			for i := range 6 {
				at := int64(112000 + 2000*i)
				f.Events = append(f.Events, debuffOn(at, d, d, rotAura), curedBy(at+100, f.Players[i%2], d, 528, rotAura))
			}
			without := score.Score([]model.Fight{f}, nil, nil, c)
			for i := range 8 {
				at := int64(126000 + 2000*i)
				f.Events = append(f.Events, debuffOn(at, d, d, rotAura), curedBy(at+100, helper, d, 2870, rotAura), curedBy(at+200, a, d, 528, rotAura))
			}
			with := score.Score([]model.Fight{f}, nil, nil, c)
			if bad := utilityOnlyAdds(with, without, a, b); len(bad) != 0 {
				t.Error(bad)
			}
			for _, p := range []model.Actor{a, b} {
				u := utilityPart(t, with, p)
				if u.Evidence.Counts["dispels_done"] != 3 || u.Evidence.Counts["dispel_opportunity_hundredths"] != 300 || u.Tenths != model.Some(1000) {
					t.Errorf("shared claim: %+v", u)
				}
			}
		})
	}
}

// Ten opportunities made the healer's sample large enough before the
// helper's application was forgiven. Don't take that lift away at the edge.
func TestA06HealerSampleFloor(t *testing.T) {
	f := utilityFight("PRIEST", "DRUID")
	h, d := f.Players[0], f.Players[2]
	f.Classes[d.ID] = "PRIEST"
	c := config(t)
	c.Scoring.Healer.UtilityMinOpportunities = 10
	for i := range 10 {
		who := h
		if i == 9 {
			who = d
		}
		at := int64(112000 + 2000*i)
		f.Events = append(f.Events, debuffOn(at, d, d, rotAura), curedBy(at+100, who, d, 528, rotAura))
	}
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), h)
	if u.Evidence.Counts["dispel_opportunity_hundredths"] != 900 || u.Evidence.Counts["dispels_done"] != 9 || u.Tenths != model.Some(1000) {
		t.Fatalf("helper erased earned credit: %+v", u)
	}
}

// An invalid removal must not even disambiguate an otherwise untyped aura.
func TestA06NoTypeLeak(t *testing.T) {
	f := utilityFight("PALADIN")
	h, d := f.Players[0], f.Players[1]
	for i := range 4 {
		at := int64(112000 + 2000*i)
		f.Events = append(f.Events, debuffOn(at, d, d, rotAura), curedBy(at+100, h, d, 4987, rotAura))
	}
	outsider := model.Actor{ID: "not-in-roster"}
	for i, e := range []model.Event{curedBy(99999, h, d, 528, rotAura), curedBy(160001, h, d, 528, rotAura), curedBy(120000, h, outsider, 528, rotAura), curedBy(120000, outsider, d, 528, rotAura)} {
		g := f
		g.Events = append(g.Events, e)
		u := utilityPart(t, score.Score([]model.Fight{g}, nil, nil, config(t)), h)
		if u.Evidence.Counts["dispels_done"] != 0 || u.Tenths.Present {
			t.Errorf("case %d: invalid removal typed the aura: %+v", i, u)
		}
	}
}
