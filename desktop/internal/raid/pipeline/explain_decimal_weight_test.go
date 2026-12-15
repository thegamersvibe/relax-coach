package pipeline

import "testing"

// The avoidable fix weighs hits as the scorer does: an officer weight is its
// decimal spelling (score.decimal), not the binary float. 10 Rotting Spit hits
// at 0.1 weigh exactly 1, a tie with 1 carrier splash hit at 1, and a tie
// keeps the carrier splash (the scorer charges the same for both).
func TestExplainAvoidableWeighsDecimalWeights(t *testing.T) {
	mech := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1263738_hits", 10, "avoidable_spell_1263738_damage", 50000,
		"avoidable_damage", 50000, "avoidable_max_health", 200000, "carrier_splash_hits", 1, "carrier_aura_1298627_hits", 1))
	section := `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":0.1}],"progressBosses":[]}`
	if _, next := explainShown(gharalisInput(t, section, mech)); !hasPrefix(next, "Keep carrier splash off the raid: 1 carrier splash hit") {
		t.Errorf("10 x 0.1 vs 1 x 1: next %q, want the carrier splash (a tie)", next)
	}
	// Control: one more spit hit (11 x 0.1 > 1) moves the fix to Rotting Spit.
	mech = part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1263738_hits", 11, "avoidable_spell_1263738_damage", 55000,
		"avoidable_damage", 55000, "avoidable_max_health", 200000, "carrier_splash_hits", 1, "carrier_aura_1298627_hits", 1))
	if _, next := explainShown(gharalisInput(t, section, mech)); !hasPrefix(next, "Move out of Rotting Spit: 11 hits") {
		t.Errorf("11 x 0.1 vs 1 x 1: next %q, want Move out of Rotting Spit: 11 hits", next)
	}
}
