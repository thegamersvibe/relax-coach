package cfg_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Scoring 1.10.5 section 5: the officers' "healer" section. Omitted means
// the built-in policy; entries can only switch things off or revert Output to
// low_health; a bad entry drops only itself, with a recorded refusal.

func healerDocument(t *testing.T, section string) []byte {
	t.Helper()
	return editedGolden(t, func(d map[string]any) { d["healer"] = json.RawMessage(section) })
}

func TestHostedHealerOmittedIsBuiltIn(t *testing.T) {
	t.Parallel()
	base, err := cfg.LoadHostedFS(shippedRules, editedGolden(t, func(map[string]any) {}))
	if err != nil {
		t.Fatal(err)
	}
	h := base.Scoring.Healer
	if h.OutputMethod != "answered" || h.TeamChargeOff || len(h.UtilityOff) != 0 || len(h.DispelOffAuras) != 0 || len(base.HostedHealerDropped()) != 0 {
		t.Fatalf("omitted section changed the policy: %+v", h)
	}
	same, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(same.Scoring.Healer, h) {
		t.Fatalf("an empty section is the built-in policy: %+v", same.Scoring.Healer)
	}
}

func TestHostedHealerSwitches(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{"output":"low_health","teamCharge":false,"utility":{"enabled":true,"dispels":false,"mana":true,"battleRez":false},"dispelDebuffs":[{"auraId":1258971,"enabled":false},{"auraId":1272973,"enabled":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	h := c.Scoring.Healer
	if h.OutputMethod != "low_health" || !h.TeamChargeOff || !slices.Equal(h.UtilityOff, []string{"battle_rez", "dispels"}) || !slices.Equal(h.DispelOffAuras, []int64{1258971}) {
		t.Fatalf("switches: %+v", h)
	}
	if len(c.HostedHealerDropped()) != 0 {
		t.Fatalf("nothing to drop: %+v", c.HostedHealerDropped())
	}
	off, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{"utility":{"enabled":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(off.Scoring.Healer.UtilityOff, []string{"battle_rez", "dispels", "mana"}) {
		t.Fatalf("utility off: %+v", off.Scoring.Healer)
	}
}

func TestHostedHealerDropsOnlyBadEntries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, section string
		want          []cfg.HostedRefusal
		check         func(cfg.Healer) bool
	}{
		{"unknown output", `{"output":"overheal","teamCharge":false}`,
			[]cfg.HostedRefusal{{"healer_output", "$.healer.output"}},
			func(h cfg.Healer) bool { return h.OutputMethod == "answered" && h.TeamChargeOff }},
		{"switch not a bool", `{"teamCharge":"no","utility":{"mana":false}}`,
			[]cfg.HostedRefusal{{"wrong_type", "$.healer.teamCharge"}},
			func(h cfg.Healer) bool { return !h.TeamChargeOff && slices.Equal(h.UtilityOff, []string{"mana"}) }},
		{"unknown key", `{"overheal":false,"utility":{"rez":false,"dispels":false}}`,
			[]cfg.HostedRefusal{{"unknown_key", "$.healer.overheal"}, {"unknown_key", "$.healer.utility.rez"}},
			func(h cfg.Healer) bool { return slices.Equal(h.UtilityOff, []string{"dispels"}) }},
		{"utility not an object", `{"utility":false,"teamCharge":false}`,
			[]cfg.HostedRefusal{{"wrong_type", "$.healer.utility"}},
			func(h cfg.Healer) bool { return len(h.UtilityOff) == 0 && h.TeamChargeOff }},
		{"bad and repeated dispel entries", `{"dispelDebuffs":[{"auraId":0,"enabled":false},{"auraId":5,"enabled":false},{"auraId":5,"enabled":false},{"auraId":6},{"auraId":7,"enabled":false,"x":1}]}`,
			[]cfg.HostedRefusal{{"invalid_spell_id", "$.healer.dispelDebuffs[0].auraId"}, {"duplicate_dispel_debuff", "$.healer.dispelDebuffs[2].auraId"}, {"missing_key", "$.healer.dispelDebuffs[3].enabled"}, {"unknown_key", "$.healer.dispelDebuffs[4].x"}},
			func(h cfg.Healer) bool { return slices.Equal(h.DispelOffAuras, []int64{5}) }},
		{"section not an object", `[1]`,
			[]cfg.HostedRefusal{{"wrong_type", "$.healer"}},
			func(h cfg.Healer) bool { return h.OutputMethod == "answered" && !h.TeamChargeOff }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, tc.section))
			if err != nil {
				t.Fatalf("a bad healer entry refused the document: %v", err)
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

// The built-in file can name the same switches; the validator checks them.
func TestHealerSwitchValidation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path  string
		value any
	}{
		{"healer.utility_off", []any{"rez"}},
		{"healer.utility_off", []any{"mana", "mana"}},
		{"healer.dispel_off_auras", []any{0}},
		{"healer.dispel_off_auras", []any{5, 5}},
	} {
		dir := copyValidationData(t)
		change(t, dir, "scoring.json", func(d map[string]any) { setScoringValue(d, tc.path, tc.value) })
		refusedField(t, dir, "scoring.json", tc.path)
	}
	dir := copyValidationData(t)
	change(t, dir, "scoring.json", func(d map[string]any) {
		setScoringValue(d, "healer.utility_off", []any{"mana"})
		setScoringValue(d, "healer.dispel_off_auras", []any{5})
		setScoringValue(d, "healer.team_charge_off", true)
	})
	load(t, dir)
}

// Scoring 1.10.5 section 13.6: "healer": {"mana": {"enabled", "capacity",
// "dryRecovery", "wastedMana"}}; omitted is on.
func TestHostedHealerManaSwitches(t *testing.T) {
	t.Parallel()
	for section, want := range map[string][]string{
		`{"mana":{"enabled":false}}`:                       {"capacity", "dry_recovery", "wasted_mana"},
		`{"mana":{"capacity":false}}`:                      {"capacity"},
		`{"mana":{"dryRecovery":false,"wastedMana":true}}`: {"dry_recovery"},
		`{"mana":{}}`: nil,
	} {
		c, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, section))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Scoring.Healer.ManaOff; !slices.Equal(got, want) || len(c.HostedHealerDropped()) != 0 {
			t.Fatalf("%s: mana off %v, dropped %v", section, got, c.HostedHealerDropped())
		}
	}
	c, err := cfg.LoadHostedFS(shippedRules, healerDocument(t, `{"mana":{"capacity":1,"rez":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.HostedHealerDropped(); !slices.Equal(got, []cfg.HostedRefusal{{"wrong_type", "$.healer.mana.capacity"}, {"unknown_key", "$.healer.mana.rez"}}) {
		t.Fatalf("dropped %v", got)
	}
}

func TestManaConfigValidation(t *testing.T) {
	for _, tc := range []struct {
		path  string
		value any
	}{
		{"healer.mana_off", []any{"overheal"}},
		{"healer.mana_off", []any{"capacity", "capacity"}},
		{"healer.mana_dry_fraction", 0},
		{"healer.mana_dry_fraction", 1},
	} {
		dir := copyValidationData(t)
		change(t, dir, "scoring.json", func(d map[string]any) { setScoringValue(d, tc.path, tc.value) })
		refusedField(t, dir, "scoring.json", tc.path)
	}
}
