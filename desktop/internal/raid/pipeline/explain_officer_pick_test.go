package pipeline

import "testing"

// The avoidable fix compares the carrier splash with the ability that has the
// most weighted hits over every listed ability, not with the top one by
// damage (the list order).
func TestExplainAvoidableFixPicksMostWeightedHits(t *testing.T) {
	// Built in (all weights 1, switch off): Boiling Water most damage on 3
	// hits, splash 4, Rotting Spit 6 hits -> Rotting Spit.
	mech := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 60000, "avoidable_spell_1263738_hits", 6, "avoidable_spell_1263738_damage", 20000,
		"avoidable_damage", 80000, "avoidable_max_health", 200000, "carrier_splash_hits", 4, "carrier_aura_1298627_hits", 4))
	if _, next := explainShown(gharalisInput(t, "", mech)); !hasPrefix(next, "Move out of Rotting Spit: 6 hits") {
		t.Errorf("built in: next %q, want Move out of Rotting Spit: 6 hits", next)
	}
	// Weighted: Rotting Spit most damage, 8 hits at 0.5 (= 4); Boiling Water
	// 5 hits at 1; splash 4 at 1 -> Boiling Water (5 > 4). Picking by raw
	// hits (Rotting Spit, 4 weighted) or by damage both give the splash.
	mech = part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1328846_hits", 5, "avoidable_spell_1328846_damage", 20000, "avoidable_spell_1263738_hits", 8, "avoidable_spell_1263738_damage", 60000,
		"avoidable_damage", 80000, "avoidable_max_health", 200000, "carrier_splash_hits", 4, "carrier_aura_1298627_hits", 4))
	if _, next := explainShown(gharalisInput(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":0.5}],"progressBosses":[]}`, mech)); !hasPrefix(next, "Move out of Boiling Water: 5 hits") {
		t.Errorf("weighted: next %q, want Move out of Boiling Water: 5 hits", next)
	}
}
