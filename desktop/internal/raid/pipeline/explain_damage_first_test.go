package pipeline

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// oneLosingPullGharalis is the review's single Gharalis pull under c: it loses
// avoidable points (points_tenths.avoidable 700) to 6 Rotting Spit hits of
// spitDamage and 2 Boiling Water hits of 60000. The evidence keys follow c's
// spell ids (c must carry the retired Rotting Spit).
func oneLosingPullGharalis(t *testing.T, c cfg.Config, spitDamage int) ExplainInput {
	t.Helper()
	spit, water := gharalisSpell(t, c, "Rotting Spit"), gharalisSpell(t, c, "Boiling Water")
	in := twoPullGharalis(t, c, spitDamage)
	in.Night.Fights = in.Night.Fights[:1]
	delete(in.Fights, "f2")
	in.Night.Fights[0].Parts[2] = part("mechanics", 850, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 700,
		spellHits(spit), 6, spellDamage(spit), spitDamage,
		spellHits(water), 2, spellDamage(water), 60000,
		"avoidable_damage", 60000+spitDamage, "avoidable_max_health", 200000))
	return in
}

// Review round 4 blocker 1: within a pull that lost avoidable points the
// built-in fix ranks the abilities by damage first, as the release base does,
// byte for byte apart from the figure, which is the applied loss since
// COMPILED D27 (the base's nominal −3.3): 2 Boiling Water hits of 60000 drive
// the fix, not 6 Rotting Spit hits of 60 or of no damage.
func TestExplainAvoidableDamageFirstWithinALosingPull(t *testing.T) {
	want := []string{"Move out of Boiling Water: 2 hits (−2.6 points on Mechanics)"}
	for _, dmg := range []int{0, 60} {
		_, next := explainShown(oneLosingPullGharalis(t, retiredConfig(t), dmg))
		if !slices.Equal(next, want) {
			t.Errorf("built in, spit damage %d: next %q, want %q (the release base)", dmg, next, want)
		}
	}
}

// A zero-damage ability never drives the fix, under an officer policy either:
// Boiling Water at weight 0.5 (2 hits weigh 1) still beats 6 Rotting Spit hits
// that did no damage. Boiling Water's pair is listed; the retired Gharalis
// entry carries Rotting Spit.
func TestExplainAvoidableZeroDamageNeverDrives(t *testing.T) {
	c := gharalisHosted(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`, nil)
	if w, _ := c.AvoidableAdjustment(3345, 1328846); w != 0.5 {
		t.Fatalf("control: Boiling Water weight %v, want 0.5", w)
	}
	_, next := explainShown(oneLosingPullGharalis(t, c, 0))
	if avoid := avoidableAdvice(next); len(avoid) != 1 || !hasPrefix(avoid, "Move out of Boiling Water: 2 hits") {
		t.Errorf("officer policy: avoidable advice %q, want Move out of Boiling Water: 2 hits", avoid)
	}
	// Only zero-damage hits in the losing pull: no ability is named.
	in := oneLosingPullGharalis(t, retiredConfig(t), 0)
	counts := in.Night.Fights[0].Parts[2].Evidence.Counts
	delete(counts, "avoidable_spell_1328846_hits")
	delete(counts, "avoidable_spell_1328846_damage")
	counts["avoidable_damage"] = 0
	if _, next := explainShown(in); len(avoidableAdvice(next)) > 0 {
		t.Errorf("built in, zero-damage hits only: avoidable advice %q, want none", avoidableAdvice(next))
	}
}
