package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// officerCarrierFight is the Gharalis water fight plus one Reeking Miasma
// splash charged to the first player as the carrier. The water hit is on the
// config's Boiling Water spell, and the splash on its carrier spell.
func officerCarrierFight(t *testing.T, c cfg.Config) model.Fight {
	t.Helper()
	f := officerWaterFight()
	water := gharalisWaterSpell(t, c)
	for i := range f.Events {
		if f.Events[i].SpellID == 1328846 {
			f.Events[i].SpellID = water
		}
	}
	a, b := f.Players[0], f.Players[1]
	boss := model.Actor{ID: f.BossUnits[0]}
	rule, _ := c.Encounter(3345)
	for _, m := range rule.Mechanics {
		if m.Charge == cfg.ChargeCarrier {
			f.Events = append(f.Events,
				mt.At(110000).Src(boss).Dst(a).Spell(m.CarrierAura, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
				mt.At(110001+*m.GraceMs).Src(a).Dst(b).Spell(m.CarrierSpellIDs[0], "Splash").Damage(1000, 0).Build())
			return f
		}
	}
	t.Fatal("encounter 3345 has no carrier mechanic")
	return f
}

// The classification count stays when officers exclude the scoring charge:
// the raid summary's death review and top abilities read it, never the
// scoring counts (absent for an excluded ability).
func TestOfficerAvoidableKeepsClassificationCount(t *testing.T) {
	f := officerWaterFight()
	for _, section := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
		`{"enabled":false,"abilities":[],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`,
	} {
		p := avoidableCounts(t, f, officerConfig(t, section), f.Players[0])
		if p.Evidence.Counts["officer_avoidable_hits.1328846"] != 1 || p.Evidence.Counts["officer_avoidable_damage.1328846"] != 30000 {
			t.Errorf("%s: classification count %+v", section, p.Evidence.Counts)
		}
	}
	if p := avoidableCounts(t, f, officerConfig(t, ""), f.Players[0]); p.Evidence.Counts["officer_avoidable_hits.1328846"] != 0 {
		t.Errorf("built-in policy wrote an officer key: %+v", p.Evidence.Counts)
	}
}

// Owner ruling: a fight the built-in policy leaves unmeasured (no max health
// in the log) stays unmeasured under any officer policy. Switching every
// damage ability off or to weight 0 must never turn it into a measured
// carrier penalty: dropping a line beats a wrong line.
// The carrier is the retired 3345 entry's; the pool is left out, so Boiling
// Water (the one listed 3345 pair) is every damage ability.
func TestOfficerAvoidableNeverMeasuresAnUnmeasuredFight(t *testing.T) {
	builtIn := gharalisOfficerConfig(t, gharalisWithoutPool, "")
	f := officerCarrierFight(t, builtIn)
	noHP := f
	noHP.Events = append([]model.Event(nil), f.Events...)
	for i := range noHP.Events {
		noHP.Events[i].HPMax = model.Opt{}
	}
	a := f.Players[0]
	if p := avoidableCounts(t, noHP, builtIn, a); p.Evidence.Counts["measured.avoidable"] != 0 {
		t.Fatalf("control: the built-in policy leaves the fight unmeasured: %+v", p.Evidence.Counts)
	}
	for _, section := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`,
	} {
		c := gharalisOfficerConfig(t, gharalisWithoutPool, section)
		p := avoidableCounts(t, noHP, c, a)
		if p.Evidence.Counts["measured.avoidable"] != 0 {
			t.Errorf("%s turned an unmeasured fight into a measured penalty: %+v", section, p.Evidence.Counts)
		}
		if _, ok := p.Evidence.Counts["points_tenths.avoidable"]; ok {
			t.Errorf("%s: unmeasured fight has avoidable points", section)
		}
		// With max health in the log the fight was measured all along: the
		// carrier charge still scores (10 points), as before the ruling.
		if q := avoidableCounts(t, f, c, a); q.Evidence.Counts["points_tenths.avoidable"] != 900 {
			t.Errorf("%s: measured carrier fight changed: %+v", section, q.Evidence.Counts)
		}
	}
}
