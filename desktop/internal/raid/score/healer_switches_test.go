package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.10.5 section 5: officer switches on healer rows. A switched-off
// measure is excluded (never 0 or 100) and the evidence names the switch.

// S1: team charge off. The unhealed verdict stays (death review), the healer
// row keeps the count, but no team 0 and no Output cap.
func TestSwitchTeamChargeOff(t *testing.T) {
	boss := fbBoss(fbBandalar)
	f := fbFight(fbBandalar, fbHit(3200, boss, fbP(1), fbOther, 2000), fbHPAt(3200, fbP(1), 3000), fbHit(5000, boss, fbP(1), fbOther, 2000), fbHPAt(5000, fbP(1), 1000),
		fbHit(7500, boss, fbP(1), fbOther, 1000), fbDied(7510, fbP(1)),
		fbHPAt(20000, fbP(2), 2000), model.Event{TimeMs: fbStart + 20100, Kind: model.Heal, Src: fbP(4), Dst: fbP(2), Amount: model.Some(1500), Overheal: model.Some(0)},
		model.Event{TimeMs: fbStart + 20200, Kind: model.Heal, Src: fbP(5), Dst: fbP(2), Amount: model.Some(500), Overheal: model.Some(0)})
	f.Roles[fbP(5).ID] = "healer" // a peer, so the individual measure is scored
	c := everyHealerConfig(t)
	ds, _, _, err := death.Review(f, f.EndMs+60000, c)
	if err != nil {
		t.Fatal(err)
	}
	on := healerOutput(t, score.Score([]model.Fight{f}, ds, nil, c))
	c.Scoring.Healer.TeamChargeOff = true
	off := healerOutput(t, score.Score([]model.Fight{f}, ds, nil, c))
	if on.Evidence.Counts["unhealed_deaths"] != 1 || off.Evidence.Counts["unhealed_deaths"] != 1 {
		t.Fatalf("the verdict stays counted: on %v off %v", on.Evidence.Counts, off.Evidence.Counts)
	}
	if off.Evidence.Counts["team_charge_off"] != 1 || off.Evidence.Text != "Team charge turned off by officers." {
		t.Fatalf("switch not named: %+v", off.Evidence)
	}
	// D7 (second opinion #8a, plan T7): the team measure is excluded
	// (absent, never 100) and Output equals the individual measure.
	oc := off.Evidence.Counts
	if !off.Tenths.Present || oc["measured.healer_team"] != 0 || oc["measured.healer_individual"] != 1 || off.Tenths.V != oc["points_tenths.healer_individual"] || off.Coverage != 100 {
		t.Fatalf("team charge off must leave Output = the individual measure: on %v off %+v", on.Tenths, off)
	}
}

func healerOutput(t *testing.T, ns []model.NightScore) model.Part {
	t.Helper()
	for _, s := range ns {
		if s.PlayerID == fbP(4).ID {
			return part(t, s, "output")
		}
	}
	t.Fatal("no healer row")
	return model.Part{}
}

// S2: Utility measures switched off are excluded; all off leaves no Utility.
func TestSwitchUtilityMeasures(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, dps := f.Players[0], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		f.Events = append(f.Events, debuffOn(at, boss, dps, rotAura), curedBy(at+500, a, dps, 528, rotAura))
	}
	c := config(t)
	c.Scoring.Healer.UtilityOff = []string{"dispels"}
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), a)
	if u.Tenths.Present || u.Evidence.Counts["dispels_done"] != 0 || u.Evidence.Counts["utility_off.dispels"] != 1 {
		t.Fatalf("dispels off: %+v", u)
	}
	if u.Evidence.Text != "Dispels turned off by officers." {
		t.Fatalf("switch not named: %q", u.Evidence.Text)
	}
}

// S3: one debuff switched off is no opportunity; the others still are.
func TestSwitchDispelAbilityOff(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, dps := f.Players[0], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		aura := int64(rotAura)
		if i%2 == 1 {
			aura = rotAura + 1
		}
		f.Events = append(f.Events, debuffOn(at, boss, dps, aura), curedBy(at+500, a, dps, 528, aura))
	}
	c := config(t)
	c.Scoring.Healer.UtilityMinOpportunities = 1
	c.Scoring.Healer.DispelOffAuras = []int64{rotAura + 1}
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), a)
	if got := u.Evidence.Counts; got["dispels_done"] != 3 || got["dispel_opportunity_hundredths"] != 150 || got["dispel_auras_off"] != 1 || got[fmt.Sprintf("dispel_off_aura.%d", rotAura+1)] != 1 {
		t.Fatalf("one debuff off: %v", got)
	}
}
