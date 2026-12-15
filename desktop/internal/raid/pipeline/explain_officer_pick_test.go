package pipeline

import "testing"

// The avoidable fix ranks the abilities by damage first, as the release base
// does (review r4 blocker 1), and compares the top one's hits with the carrier
// splash; an officer weight scales the ability's damage and hits.
func TestExplainAvoidableFixRanksByDamage(t *testing.T) {
	// Built in: Boiling Water most damage on 3 hits, Rotting Spit 6 hits,
	// splash 4 -> the splash (4 >= 3), the release base's pick.
	mech := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 60000, "avoidable_spell_1263738_hits", 6, "avoidable_spell_1263738_damage", 20000,
		"avoidable_damage", 80000, "avoidable_max_health", 200000, "carrier_splash_hits", 4, "carrier_aura_1298627_hits", 4))
	if _, next := explainShown(gharalisInput(t, "", mech)); !hasPrefix(next, "Keep carrier splash off the raid: 4 carrier splash hits") {
		t.Errorf("built in: next %q, want Keep carrier splash off the raid: 4 carrier splash hits", next)
	}
	// Weighted: Rotting Spit most damage (60000 on 8 hits) at 0.25 weighs
	// 15000 on 2 hits; Boiling Water 20000 on 5 hits at 1; splash 4 ->
	// Boiling Water (5 > 4). Unweighted damage would pick Rotting Spit, whose
	// 2 weighted hits lose to the splash.
	mech = part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1328846_hits", 5, "avoidable_spell_1328846_damage", 20000, "avoidable_spell_1263738_hits", 8, "avoidable_spell_1263738_damage", 60000,
		"avoidable_damage", 80000, "avoidable_max_health", 200000, "carrier_splash_hits", 4, "carrier_aura_1298627_hits", 4))
	if _, next := explainShown(gharalisInput(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":0.25}],"progressBosses":[]}`, mech)); !hasPrefix(next, "Move out of Boiling Water: 5 hits") {
		t.Errorf("weighted: next %q, want Move out of Boiling Water: 5 hits", next)
	}
}
