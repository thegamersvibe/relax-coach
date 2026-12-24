package score_test

import (
	"maps"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// withoutPenalty is c with one count penalty removed: a compatible bundle the
// loader accepts (cfg/validate.go) whose built-in policy leaves the part that
// needs the penalty unmeasured.
func withoutPenalty(c cfg.Config, key string) cfg.Config {
	c.Scoring.CountPenalties = maps.Clone(c.Scoring.CountPenalties)
	delete(c.Scoring.CountPenalties, key)
	return c
}

// buiden review blocker 1: eligibility (role, penalties, max health) comes
// from the built-in mechanic set. A fight the built-in policy leaves
// unmeasured because a penalty is missing from the bundle stays unmeasured
// under any officer switch, weight 0 included: switching off the mechanic that
// needs the missing penalty never lets the other one score alone.
func TestOfficerAvoidableNeverScoresAPartMissingItsPenalty(t *testing.T) {
	t.Parallel()
	// The officer entries name the listed spell 1328846: the carrier there
	// (Boiling Water moved to 1298630) in the first case, Boiling Water as the
	// only damage ability (no pool) in the second.
	for _, tc := range []struct {
		name, penalty string
		rules         gharalisVariant
		sections      []string
	}{
		{"carrier_splash_hit missing, carrier off", "carrier_splash_hit", gharalisCarrierOnListed, []string{
			`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
			`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`,
		}},
		{"avoidable_per_maxhp missing, damage abilities off", "avoidable_per_maxhp", gharalisWithoutPool, []string{
			`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
			`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`,
		}},
	} {
		builtIn := withoutPenalty(gharalisOfficerConfig(t, tc.rules, ""), tc.penalty)
		f := officerCarrierFight(t, builtIn)
		a := f.Players[0]
		if p := avoidableCounts(t, f, builtIn, a); p.Evidence.Counts["measured.avoidable"] != 0 {
			t.Fatalf("%s: control: the built-in policy leaves the part unmeasured: %+v", tc.name, p.Evidence.Counts)
		}
		for _, section := range tc.sections {
			p := avoidableCounts(t, f, withoutPenalty(gharalisOfficerConfig(t, tc.rules, section), tc.penalty), a)
			if p.Evidence.Counts["measured.avoidable"] != 0 {
				t.Errorf("%s: %s scored a part the built-in policy leaves unmeasured: points_tenths.avoidable=%d", tc.name, section, p.Evidence.Counts["points_tenths.avoidable"])
			}
		}
	}
}
