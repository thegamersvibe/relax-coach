package score_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func officerConfig(t *testing.T, section string) cfg.Config {
	t.Helper()
	return hostedConfig(t, os.DirFS(rulesDir), section)
}

func officerWaterFight() model.Fight {
	f := fixture("dps", "dps")
	f.EncounterID = 3345
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events, maxHealth(a, 101000, 100000), mt.At(103000).Src(boss).Dst(a).Spell(1328846, "Boiling Water").Damage(30000, 0).Build())
	return f
}

func TestOfficerAvoidableWeightAndOff(t *testing.T) {
	t.Parallel()
	f := officerWaterFight()
	for _, tc := range []struct {
		section string
		points  int64
		note    string
	}{
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`, 1000, "Boiling Water: turned off by officers"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`, 850, "Boiling Water: weight 0.5 set by officers"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`, 1000, "Boiling Water: weight 0 set by officers"},
	} {
		t.Run(tc.note, func(t *testing.T) {
			c := officerConfig(t, tc.section)
			p := avoidableCounts(t, f, c, f.Players[0])
			if p.Evidence.Counts["points_tenths.avoidable"] != tc.points {
				t.Fatalf("points: %+v", p)
			}
			if !strings.Contains(p.Evidence.Text, tc.note) || !strings.Contains(p.Evidence.Text, "30000") {
				t.Fatalf("missing factual officer explanation: %q", p.Evidence.Text)
			}
			if q := avoidableCounts(t, f, c, f.Players[1]); strings.Contains(q.Evidence.Text, "officers") {
				t.Fatal("invented an override impact for an unhit player")
			}
		})
	}
}

func TestOfficerAvoidableGlobalAndProgress(t *testing.T) {
	f := officerWaterFight()
	for _, section := range []string{
		`{"enabled":false,"abilities":[],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
	} {
		c := officerConfig(t, section)
		for _, success := range []int64{0, 1} {
			f.Success = model.Some(success)
			p := avoidableCounts(t, f, c, f.Players[0])
			if p.Evidence.Counts["measured.avoidable"] != 1 || p.Evidence.Counts["points_tenths.avoidable"] != 1000 || p.Evidence.Counts["avoidable_damage"] != 0 {
				t.Fatalf("off must remove charges without removing measured weight: %+v", p)
			}
			if !strings.Contains(p.Evidence.Text, "turned off by officers") {
				t.Fatalf("missing explanation: %q", p.Evidence.Text)
			}
		}
	}
	// Another boss's progress designation must not disable this boss.
	c := officerConfig(t, `{"enabled":true,"abilities":[],"progressBosses":[3337]}`)
	if p := avoidableCounts(t, f, c, f.Players[0]); p.Evidence.Counts["points_tenths.avoidable"] != 700 {
		t.Fatalf("other boss disabled: %+v", p)
	}
}

func TestOfficerAvoidableUnmeasuredExplanation(t *testing.T) {
	f := officerWaterFight()
	a := f.Players[0]
	c := officerConfig(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	for i := range f.Events {
		f.Events[i].HPMax = model.Opt{}
	}
	p := avoidableCounts(t, f, c, a)
	if p.Evidence.Counts["measured.avoidable"] != 0 {
		t.Fatal("fixture must lack the max-health denominator")
	}
	if !strings.Contains(p.Evidence.Text, "30000 damage not scored (avoidable unmeasured)") {
		t.Fatalf("claimed a weighted charge without a score: %q", p.Evidence.Text)
	}
}

// The officer vocabulary lists one 3345 spell (1328846), so the carrier and
// the water are switched in two configs: the retired Reeking Miasma rule moved
// onto 1328846 at weight 0.5 (the water, which the officers had switched off,
// leaves the fight), and the retired entry with the water off.
func TestOfficerAvoidableCarrierAndAdmission(t *testing.T) {
	f := officerWaterFight()
	f.Events = f.Events[:len(f.Events)-1] // the Boiling Water hit
	a, b := f.Players[0], f.Players[1]
	boss := model.Actor{ID: f.BossUnits[0]}
	c := gharalisOfficerConfig(t, gharalisCarrierOnListed, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	waterOff := gharalisOfficerConfig(t, retiredGharalis, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`)
	rule, _ := c.Encounter(3345)
	var carrier cfg.Mechanic
	var water cfg.Mechanic
	for _, m := range rule.Mechanics {
		if m.Charge == cfg.ChargeCarrier {
			carrier = m
		}
	}
	waterRule, _ := waterOff.Encounter(3345)
	for _, m := range waterRule.Mechanics {
		if m.Spell.ID == 1328846 {
			water = m
		}
	}
	if carrier.Spell.ID != listedGharalisSpell || water.ExemptAura == 0 {
		t.Fatalf("setup: carrier %+v water %+v", carrier, water)
	}
	f.Events = append(f.Events,
		mt.At(110000).Src(boss).Dst(a).Spell(carrier.CarrierAura, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(110001+*carrier.GraceMs).Src(a).Dst(b).Spell(carrier.CarrierSpellIDs[0], "Splash").Damage(1000, 0).Build(),
	)
	p := avoidableCounts(t, f, c, a)
	if p.Evidence.Counts["points_tenths.avoidable"] != 950 || p.Evidence.Counts["carrier_splash_hits"] != 1 {
		t.Fatalf("carrier weight: %+v", p)
	}
	lines := score.OfficerAvoidableExplanations(3345, p.Evidence.Counts, c)
	if !strings.Contains(strings.Join(lines, " "), "Reeking Miasma: weight 0.5 set by officers; 1 splash hits weighted.") {
		t.Fatalf("carrier explanation: %v", lines)
	}
	q := avoidableCounts(t, f, c, b)
	if len(score.OfficerAvoidableExplanations(3345, q.Evidence.Counts, c)) != 0 {
		t.Fatal("carrier victim received the carrier's officer charge")
	}
	// Required washing remains exempt even when this ability is switched off:
	// do not invent an ignored penalty for a hit that never qualified.
	exempt := officerWaterFight()
	exempt.Events = append(exempt.Events[:len(exempt.Events)-1],
		mt.At(102000).Src(boss).Dst(a).Spell(water.ExemptAura, "Required wash").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(103000).Src(boss).Dst(a).Spell(water.Spell.ID, "Boiling Water").Damage(30000, 0).Build())
	p = avoidableCounts(t, exempt, waterOff, a)
	if len(score.OfficerAvoidableExplanations(3345, p.Evidence.Counts, waterOff)) != 0 {
		t.Fatal("exempt hit was presented as an officer-forgiven mistake")
	}
}

// Two listed abilities of one boss at different weights: the officer
// vocabulary lists two spells of the Battalion (3339), Boulder Toss (every
// hit admitted, like Boiling Water) and Fel Fire (a stay rule: a hit 750-1300
// ms after his previous one is admitted, like Rotting Spit).
func TestOfficerAvoidableScopeAndExactWeights(t *testing.T) {
	t.Parallel()
	c := officerConfig(t, `{"enabled":true,"abilities":[{"encounterId":3339,"spellId":1291088,"enabled":true,"weight":0.5},{"encounterId":3339,"spellId":1313148,"enabled":true,"weight":0.25},{"encounterId":3337,"spellId":1250494,"enabled":false}],"progressBosses":[]}`)
	requireNoDroppedEntry(t, c)
	c.Scoring.CountPenalties["avoidable_per_maxhp"] = 50 // keeps a half tenth to round (91.25)
	f := officerWaterFight()
	f.EncounterID = 3339
	f.Events[len(f.Events)-1].SpellID = 1291088 // the 30000 hit: Boulder Toss
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events,
		mt.At(105000).Src(boss).Dst(a).Spell(1313148, "Fel Fire").Damage(10000, 0).Build(),
		mt.At(106000).Src(boss).Dst(a).Spell(1313148, "Fel Fire").Damage(10000, 0).Build())
	p := avoidableCounts(t, f, c, a)
	// Weight each ability before summing, preserve reaction admission, round once.
	if p.Evidence.Counts["points_tenths.avoidable"] != 913 || p.Evidence.Counts["avoidable_damage"] != 40000 {
		t.Fatalf("mixed weights: %+v", p)
	}
	f.EncounterID = 3337
	f.Roles[a.ID] = "tank"
	f.Events = append(f.Events, mt.At(107000).Src(boss).Dst(a).Spell(1250494, "Wild Slash").Damage(30000, 0).Build())
	p = avoidableCounts(t, f, c, a)
	if len(score.OfficerAvoidableExplanations(3337, p.Evidence.Counts, c)) != 0 {
		t.Fatal("tank-exempt slash received an officer override explanation")
	}
}

func TestOfficerAvoidableSummaryBoundAndNoDeathReclassification(t *testing.T) {
	f := officerWaterFight()
	a := f.Players[0]
	// The retired 3345 entry: three abilities (no officer entry names one).
	off := gharalisOfficerConfig(t, retiredGharalis, `{"enabled":false,"abilities":[],"progressBosses":[]}`)
	baseline := gharalisOfficerConfig(t, retiredGharalis, "")
	ds := []model.Death{mt.DeathOf(a, f.ID, 104000, model.CauseAvoidable).Owner(model.OwnerPlayer, a.Name).Build()}
	before := part(t, playerScore(t, score.Score([]model.Fight{f}, ds, nil, baseline), a), "mechanics")
	after := part(t, playerScore(t, score.Score([]model.Fight{f}, ds, nil, off), a), "mechanics")
	if before.Evidence.Counts["owned_deaths"] != after.Evidence.Counts["owned_deaths"] || before.Evidence.Counts["points_tenths.deaths"] != after.Evidence.Counts["points_tenths.deaths"] {
		t.Fatal("avoidable switch suppressed generic death accountability")
	}
	if err := score.ValidatePart(after); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{"officer_avoidable_damage.1263738": 1234567, "officer_avoidable_damage.1328846": 2345678, "officer_carrier_hits.1298630": 12}
	if lines := score.OfficerAvoidableExplanations(3345, counts, off); len(lines) != 3 {
		t.Fatalf("full explanations dropped: %v", lines)
	}
}

func TestOfficerAvoidableNeutralIsByteIdentical(t *testing.T) {
	t.Parallel()
	f := officerWaterFight()
	base := officerConfig(t, "")
	want, _ := json.Marshal(score.Score([]model.Fight{f}, nil, nil, base))
	for _, section := range []string{
		`{"enabled":true,"abilities":[],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":1}],"progressBosses":[]}`,
	} {
		c := officerConfig(t, section)
		got, _ := json.Marshal(score.Score([]model.Fight{f}, nil, nil, c))
		if string(got) != string(want) {
			t.Fatal("neutral policy changed score/evidence bytes")
		}
		if !reflect.DeepEqual(c.Encounters, base.Encounters) || c.Scoring.Version != base.Scoring.Version || c.ConfigVersion() != base.ConfigVersion() {
			t.Fatal("policy changed mechanic facts or content/revision provenance")
		}
	}
}

// Officer explanations report what the measure would have charged: hits after
// the wipe call are never charged (cfg.WipeCall), so they are not "excluded"
// or "weighted" either.
func TestOfficerAvoidableAfterWipeCall(t *testing.T) {
	wipe := []model.Event{fbDied(20000, fbP(3)), fbDied(20100, fbP(2)), fbDied(20200, fbP(5))}
	mechanics := func(f model.Fight, c cfg.Config) model.Part {
		t.Helper()
		for _, ns := range score.Score([]model.Fight{f}, nil, nil, c) {
			if ns.PlayerID != fbP(1).ID {
				continue
			}
			for _, fs := range ns.Fights {
				for _, p := range fs.Parts {
					if p.Name == "mechanics" {
						return p
					}
				}
			}
		}
		t.Fatal("mechanics part absent")
		return model.Part{}
	}
	t.Run("water_off", func(t *testing.T) {
		c := officerConfig(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`)
		f := fbFight(fbGharalis, append(wipe, fbHit(8000, fbP(1), fbP(1), fbWater, 3093), fbHit(25000, fbP(1), fbP(1), fbWater, 5000))...)
		f.Success = model.Some(0)
		p := mechanics(f, c)
		if got := p.Evidence.Counts["officer_avoidable_damage.1328846"]; got != 3093 {
			t.Fatalf("excluded damage %d, want 3093 (the hit after the wipe call was never charged)", got)
		}
		if !strings.Contains(p.Evidence.Text, "3093 damage excluded") {
			t.Fatalf("explanation: %q", p.Evidence.Text)
		}
	})
	t.Run("miasma_weighted", func(t *testing.T) {
		// The retired Reeking Miasma rule on the listed spell 1328846.
		c := gharalisOfficerConfig(t, gharalisCarrierOnListed, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
		f := fbFight(fbGharalis, append(wipe, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(8000, fbP(1), fbP(6), listedGharalisSpell, 361), fbHit(25000, fbP(1), fbP(6), listedGharalisSpell, 361))...)
		f.Success = model.Some(0)
		p := mechanics(f, c)
		if got := p.Evidence.Counts["officer_carrier_hits.1328846"]; got != 1 {
			t.Fatalf("weighted carrier hits %d, want 1", got)
		}
		if got := p.Evidence.Counts["carrier_splash_hits"]; got != 1 {
			t.Fatalf("charged carrier hits %d, want 1", got)
		}
	})
}
