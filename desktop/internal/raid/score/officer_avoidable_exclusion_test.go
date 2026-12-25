package score_test

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Review round 3 non-blocking 6, contract: when the officer policy takes
// every admitted ability out of the charge (avoidable switched off globally,
// or the boss marked progress), the evidence still names each one, the
// carrier included, as excluded. The weight stays, but no carrier charge
// or built-in carrier count remains. F1 holds: a part
// the built-in policy leaves unmeasured (here: no max health of his in the
// log) writes no officer carrier count.
func TestOfficerExclusionEvidenceNamesTheCarrier(t *testing.T) {
	t.Parallel()
	for name, section := range map[string]string{
		"global off":    `{"enabled":false,"abilities":[],"progressBosses":[]}`,
		"progress boss": `{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
	} {
		// The carrier is the retired 3345 entry's (no officer entry names it).
		c := gharalisOfficerConfig(t, retiredGharalis, section)
		f := officerCarrierFight(t, c)
		a := f.Players[0]
		rule, _ := c.Encounter(3345)
		var water, carrier string
		for _, m := range rule.Mechanics {
			switch {
			case m.Spell.ID == 1328846:
				water = m.Spell.Name
			case m.Charge == cfg.ChargeCarrier:
				carrier = m.Spell.Name
			}
		}
		p := avoidableCounts(t, f, c, a)
		lines := score.OfficerAvoidableExplanations(3345, p.Evidence.Counts, c)
		for _, ability := range []string{water, carrier} {
			found := false
			for _, l := range lines {
				found = found || strings.HasPrefix(l, ability+":") && strings.HasSuffix(l, "excluded.")
			}
			if !found {
				t.Errorf("%s: evidence %q does not name %s as excluded", name, lines, ability)
			}
		}
		if p.Evidence.Counts["measured.avoidable"] != 1 || p.Evidence.Counts["points_tenths.avoidable"] != 1000 {
			t.Errorf("%s: complete observation lost weight or retained a penalty", name)
		}
		// A switch must not introduce measurement where no mechanic applies.
		other := f
		other.EncounterID = 3338
		if avoidableCounts(t, other, c, a).Evidence.Counts["measured.avoidable"] != 0 {
			t.Errorf("%s: invented an avoidable measure", name)
		}
		if _, ok := p.Evidence.Counts["carrier_splash_hits"]; ok {
			t.Errorf("%s: scoring changed: built-in carrier count written", name)
		}
		noMaxHP := f
		noMaxHP.Events = nil
		for _, e := range f.Events {
			if e.InfoUnit != a.ID {
				noMaxHP.Events = append(noMaxHP.Events, e)
			}
		}
		q := avoidableCounts(t, noMaxHP, c, a)
		for k := range q.Evidence.Counts {
			if strings.HasPrefix(k, "officer_carrier_hits.") {
				t.Errorf("%s: no max health (built in: unmeasured): %s written", name, k)
			}
		}
	}
}
