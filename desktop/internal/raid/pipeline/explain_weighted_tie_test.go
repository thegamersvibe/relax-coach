package pipeline

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Review r5 blocker 1: when the weighted damage ties, the ability with more
// weighted hits wins (then the name), and that winner is what the carrier
// splash is compared with. Rotting Spit 2 hits / 120000 at weight w, Boiling
// Water 3 hits / 60000 at weight 1: at w=0.5 both weigh 60000 and Boiling
// Water's 3 hits beat Rotting Spit's 1.
func TestExplainAvoidableWeightedDamageTieRanksByHits(t *testing.T) {
	policy := func(w string) string {
		return `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":` + w + `}],"progressBosses":[]}`
	}
	mech := func(splash int) model.Part {
		return part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
			"avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 60000, "avoidable_spell_1263738_hits", 2, "avoidable_spell_1263738_damage", 120000,
			"avoidable_damage", 180000, "avoidable_max_health", 200000, "carrier_splash_hits", splash, "carrier_aura_1298627_hits", splash))
	}
	for _, tc := range []struct {
		w      string
		splash int
		want   string
	}{
		{"0.4999", 0, "Move out of Boiling Water: 3 hits"},
		{"0.5", 0, "Move out of Boiling Water: 3 hits"},
		{"0.5001", 0, "Move out of Rotting Spit: 2 hits"},
		// the tie's winner (3 weighted hits) against 2 charged splash hits
		{"0.5", 2, "Move out of Boiling Water: 3 hits"},
	} {
		if _, next := explainShown(gharalisInput(t, policy(tc.w), mech(tc.splash))); !hasPrefix(next, tc.want) {
			t.Errorf("weight %s, splash %d: next %q, want %s", tc.w, tc.splash, next, tc.want)
		}
	}
}

// When weighted damage and weighted hits both tie, the name decides:
// Rotting Spit 2 hits / 120000 at weight 0.5 and Boiling Water 1 hit / 60000
// both weigh 60000 on 1 hit -> Boiling Water.
func TestExplainAvoidableWeightedFullTieRanksByName(t *testing.T) {
	mech := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1328846_hits", 1, "avoidable_spell_1328846_damage", 60000, "avoidable_spell_1263738_hits", 2, "avoidable_spell_1263738_damage", 120000,
		"avoidable_damage", 180000, "avoidable_max_health", 200000))
	policy := `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":0.5}],"progressBosses":[]}`
	if _, next := explainShown(gharalisInput(t, policy, mech)); !hasPrefix(next, "Move out of Boiling Water: 1 hit") {
		t.Errorf("next %q, want Move out of Boiling Water: 1 hit", next)
	}
}

// The mirror of the review probe, where the name would pick the other
// ability: Boiling Water 2 hits / 120000 at weight 0.5 and Rotting Spit
// 3 hits / 60000 both weigh 60000; Rotting Spit's 3 weighted hits beat
// Boiling Water's 1, so hits decide before the name.
func TestExplainAvoidableWeightedDamageTieHitsBeforeName(t *testing.T) {
	mech := part("mechanics", 500, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 500,
		"avoidable_spell_1328846_hits", 2, "avoidable_spell_1328846_damage", 120000, "avoidable_spell_1263738_hits", 3, "avoidable_spell_1263738_damage", 60000,
		"avoidable_damage", 180000, "avoidable_max_health", 200000))
	policy := `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`
	if _, next := explainShown(gharalisInput(t, policy, mech)); !hasPrefix(next, "Move out of Rotting Spit: 3 hits") {
		t.Errorf("next %q, want Move out of Rotting Spit: 3 hits", next)
	}
}
