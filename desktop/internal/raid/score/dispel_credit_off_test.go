package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

const (
	decayBoss = 3344
	mycosis   = 1258971
	abolish   = 552
)

// bannedCureFight: eight applications of aura on a warrior, each removed by the
// first player with spell. Two capable healers owe four each. With later
// set, the second healer casts Cure Disease on the same application after it.
func bannedCureFight(role, class string, encounter, aura, spell int64, later bool) model.Fight {
	f := fixture(role, "healer", "healer", "dps")
	f.EncounterID = encounter
	a, b, h, d := f.Players[0], f.Players[1], f.Players[2], f.Players[3]
	f.Classes = map[string]string{a.ID: class, b.ID: "PRIEST", h.ID: "DRUID", d.ID: "WARRIOR"}
	for i := range int64(8) {
		at := 112000 + 2000*i
		f.Events = append(f.Events, debuffOn(at, d, d, aura), curedBy(at+100, a, d, spell, aura))
		if later {
			f.Events = append(f.Events, curedBy(at+200, b, d, 528, aura))
		}
	}
	return f
}

// T3.1: Abolish Disease on Mycosis claims the application for no credit, in
// the healer path and the role path, and a later cure of the same
// application earns nothing either.
func TestDispelCreditOffClaimsWithoutCredit(t *testing.T) {
	c := config(t)
	for _, role := range []string{"healer", "dps", "tank"} {
		t.Run(role, func(t *testing.T) {
			f := bannedCureFight(role, "PRIEST", decayBoss, mycosis, abolish, true)
			ns := score.Score([]model.Fight{f}, nil, nil, c)
			got := utilityPart(t, ns, f.Players[0])
			if e := got.Evidence.Counts; e["dispels_done"] != 0 || e["points_tenths.dispels"] != 0 || e["dispel_opportunity_hundredths"] != 400 {
				t.Errorf("banned removal credited: %+v", got)
			}
			if role != "healer" && (got.Tenths.Present || got.Evidence.Counts["dispels"] != 8) {
				t.Errorf("role part built, or the raw count lost: %+v", got)
			}
			if e := utilityPart(t, ns, f.Players[1]).Evidence.Counts; e["dispels_done"] != 0 {
				t.Errorf("claim passed to the later cure: %v", e)
			}
		})
	}
}

// T3.2: the manual cures of Mycosis keep their credit there.
func TestDispelCreditOffManualCuresKeepCredit(t *testing.T) {
	c := config(t)
	for _, tc := range []struct {
		class string
		spell int64
	}{{"PRIEST", 528}, {"SHAMAN", 2870}, {"PALADIN", 4987}} {
		for _, role := range []string{"healer", "dps"} {
			f := bannedCureFight(role, tc.class, decayBoss, mycosis, tc.spell, false)
			if tc.spell == 4987 {
				// Cleanse alone does not pin the aura's type: one Cure Disease does.
				d := f.Players[3]
				f.Events = append(f.Events, debuffOn(130000, d, d, mycosis), curedBy(130100, f.Players[1], d, 528, mycosis))
			}
			u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
			if u.Evidence.Counts["dispels_done"] != 8 || u.Tenths != model.Some(1000) {
				t.Errorf("%s %s %d: %+v", role, tc.class, tc.spell, u)
			}
		}
	}
}

// T3.3: Abolish Disease on another encounter or another disease is credited.
func TestDispelCreditOffOnlyThatEncounterAndAura(t *testing.T) {
	c := config(t)
	for _, tc := range []struct {
		name            string
		encounter, aura int64
	}{{"other_encounter", 3345, mycosis}, {"unknown_encounter", 7, mycosis}, {"other_disease", decayBoss, rotAura}} {
		for _, role := range []string{"healer", "dps"} {
			f := bannedCureFight(role, "PRIEST", tc.encounter, tc.aura, abolish, false)
			u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
			if u.Evidence.Counts["dispels_done"] != 8 || u.Tenths != model.Some(1000) {
				t.Errorf("%s %s: %+v", tc.name, role, u)
			}
		}
	}
}

// T3.4: the officers' aura switch still wins: no opportunity at all, for a
// banned and for a credited removal alike.
func TestDispelCreditOffOfficerSwitchWins(t *testing.T) {
	c := config(t)
	c.Scoring.Healer.DispelOffAuras = []int64{mycosis}
	for _, spell := range []int64{abolish, 528} {
		f := bannedCureFight("healer", "PRIEST", decayBoss, mycosis, spell, false)
		u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
		if e := u.Evidence.Counts; e["dispels_done"] != 0 || e["dispel_opportunity_hundredths"] != 0 || e["dispel_auras_off"] != 1 || u.Tenths.Present {
			t.Errorf("%d: %+v", spell, u)
		}
	}
}

// A helper's banned removal takes the application off the healers' share, as
// any helper removal does: the ban changes the remover's credit only.
func TestDispelCreditOffHelperForgivenessUnchanged(t *testing.T) {
	c := config(t)
	run := func(spell int64) map[string]int64 {
		f := bannedCureFight("dps", "PRIEST", decayBoss, mycosis, spell, false)
		return utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[1]).Evidence.Counts
	}
	banned, manual := run(abolish), run(528)
	if banned["dispel_forgiven_hundredths"] != 800 || banned["dispel_forgiven_hundredths"] != manual["dispel_forgiven_hundredths"] || banned["dispels_done"] != 0 {
		t.Fatalf("banned %v manual %v", banned, manual)
	}
}

// The healer-proof replay (it runs once a helper's removal is forgiven) gives
// no credit for a banned removal either.
func TestDispelCreditOffHealerProofReplay(t *testing.T) {
	c := config(t)
	run := func(spell int64) model.Part {
		f := bannedCureFight("healer", "PRIEST", decayBoss, mycosis, spell, false)
		helper, d := f.Players[3], f.Players[3]
		f.Classes[helper.ID] = "SHAMAN"
		f.Events = append(f.Events, debuffOn(130000, d, d, mycosis), curedBy(130100, helper, d, 2870, mycosis))
		return utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
	}
	if u := run(528); u.Evidence.Counts["dispels_done"] != 8 || u.Evidence.Counts["dispel_forgiven_hundredths"] != 50 || u.Tenths != model.Some(1000) {
		t.Fatalf("control: %+v", u)
	}
	u := run(abolish)
	if e := u.Evidence.Counts; e["dispels_done"] != 0 || e["dispel_forgiven_hundredths"] != 50 || e["points_tenths.dispels"] != 0 || e["dispel_healer_proof"] != 0 || (u.Tenths.Present && u.Tenths.V != 0) {
		t.Fatalf("replay credited a banned removal: %+v", u)
	}
}
