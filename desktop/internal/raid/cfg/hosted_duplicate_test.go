package cfg_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// D5 (review S3, second opinion #4): a repeated hosted key is dropped, every
// occurrence, with the duplicate_key refusal; the built-in value applies and
// valid siblings still apply. The shared parser does this for every soft
// section.
func TestHostedDuplicateKeyDropsEveryOccurrence(t *testing.T) {
	t.Parallel()
	for _, section := range []string{`{"killsOnly":true,"killsOnly":false}`, `{"killsOnly":false,"killsOnly":true}`, `{"killsOnly":true,"killsOnly":true}`} {
		c, err := cfg.LoadHostedFS(shippedRules, nightDocument(t, section))
		if err != nil {
			t.Fatal(err)
		}
		if c.Scoring.Night.KillsOnly || c.NightMode() != "" {
			t.Fatalf("%s: a refused duplicate still applied", section)
		}
		if got, want := c.HostedNightDropped(), []cfg.HostedRefusal{{"duplicate_key", "$.night.killsOnly"}}; !slices.Equal(got, want) {
			t.Fatalf("%s: dropped %+v, want %+v", section, got, want)
		}
	}
	for _, tc := range []struct {
		name, section string
		want          []cfg.HostedRefusal
		check         func(cfg.Healer) bool
	}{
		{"output", `{"output":"low_health","output":"answered","teamCharge":false}`,
			[]cfg.HostedRefusal{{"duplicate_key", "$.healer.output"}},
			func(h cfg.Healer) bool { return h.OutputMethod == "answered" && h.TeamChargeOff }},
		{"output reversed", `{"output":"answered","output":"low_health"}`,
			[]cfg.HostedRefusal{{"duplicate_key", "$.healer.output"}},
			func(h cfg.Healer) bool { return h.OutputMethod == "answered" }},
		{"teamCharge", `{"teamCharge":false,"teamCharge":false,"utility":{"dispels":false}}`,
			[]cfg.HostedRefusal{{"duplicate_key", "$.healer.teamCharge"}},
			func(h cfg.Healer) bool { return !h.TeamChargeOff && slices.Equal(h.UtilityOff, []string{"dispels"}) }},
		{"nested utility flag", `{"utility":{"dispels":false,"dispels":true,"mana":false}}`,
			[]cfg.HostedRefusal{{"duplicate_key", "$.healer.utility.dispels"}},
			func(h cfg.Healer) bool { return slices.Equal(h.UtilityOff, []string{"mana"}) }},
		{"nested mana flag", `{"mana":{"capacity":false,"capacity":false,"wastedMana":false}}`,
			[]cfg.HostedRefusal{{"duplicate_key", "$.healer.mana.capacity"}},
			func(h cfg.Healer) bool { return slices.Equal(h.ManaOff, []string{"wasted_mana"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, tc.section))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.HostedHealerDropped(); !slices.Equal(got, tc.want) {
				t.Fatalf("dropped %+v, want %+v", got, tc.want)
			}
			if !tc.check(c.Scoring.Healer) {
				t.Fatalf("kept policy %+v", c.Scoring.Healer)
			}
		})
	}
}

// D6 (review S6): the hosted field is healer.dispelDebuffs[{auraId,
// enabled}]: the id is the harmful aura on the raid member, which joins
// scoring.healer.dispel_off_auras. The old name is an unknown key.
func TestHostedDispelDebuffs(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{"dispelDebuffs":[{"auraId":1258971,"enabled":false},{"auraId":1272973,"enabled":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Scoring.Healer.DispelOffAuras, []int64{1258971}) || len(c.HostedHealerDropped()) != 0 {
		t.Fatalf("dispel debuffs: %+v dropped %+v", c.Scoring.Healer.DispelOffAuras, c.HostedHealerDropped())
	}
	bad, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{"dispelDebuffs":[{"auraId":0,"enabled":false},{"auraId":5,"enabled":false},{"auraId":5,"enabled":false},{"spellId":6,"enabled":false}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []cfg.HostedRefusal{{"invalid_spell_id", "$.healer.dispelDebuffs[0].auraId"}, {"duplicate_dispel_debuff", "$.healer.dispelDebuffs[2].auraId"}, {"unknown_key", "$.healer.dispelDebuffs[3].spellId"}, {"missing_key", "$.healer.dispelDebuffs[3].auraId"}}
	if got := bad.HostedHealerDropped(); !slices.Equal(got, want) || !slices.Equal(bad.Scoring.Healer.DispelOffAuras, []int64{5}) {
		t.Fatalf("dropped %+v (want %+v), auras %v", got, want, bad.Scoring.Healer.DispelOffAuras)
	}
	old, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{"dispelAbilities":[{"spellId":1258971,"enabled":false}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := old.HostedHealerDropped(); !slices.Equal(got, []cfg.HostedRefusal{{"unknown_key", "$.healer.dispelAbilities"}}) || len(old.Scoring.Healer.DispelOffAuras) != 0 {
		t.Fatalf("old key: dropped %+v auras %v", got, old.Scoring.Healer.DispelOffAuras)
	}
}
