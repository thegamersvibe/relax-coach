package cfg_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// One bad avoidable entry never costs the guild its raid rules: the app drops
// that entry, keeps every other entry and the rest of the document, and
// records why (reason and path, as the site's save would name it).
func TestHostedAvoidableKeepsValidEntries(t *testing.T) {
	t.Parallel()
	section := `{"enabled":true,"abilities":[{"encounterId":3337,"spellId":1250396,"enabled":false},{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[999,3338]}`
	raw := avoidableDocument(t, section)
	doc, refused := readHosted(raw)
	if refused != nil {
		t.Fatalf("whole document refused: %+v", refused)
	}
	want := []cfg.HostedRefusal{
		{Reason: "unknown_avoidable_spell", Path: "$.avoidable.abilities[0].spellId"},
		{Reason: "unknown_encounter", Path: "$.avoidable.progressBosses[0]"},
	}
	if !reflect.DeepEqual(doc.AvoidableDropped, want) {
		t.Fatalf("dropped %+v, want %+v", doc.AvoidableDropped, want)
	}
	if got := doc.Avoidable; got == nil || !got.Enabled || len(got.Abilities) != 1 || got.Abilities[0] != (cfg.HostedAvoidableAbility{EncounterID: 3345, SpellID: 1328846, Enabled: true, Weight: 0.5}) || !reflect.DeepEqual(got.ProgressBosses, []int64{3338}) {
		t.Fatalf("kept policy %+v", got)
	}
	c := hostedConfig(t, raw)
	if !c.RulesSource().Hosted {
		t.Fatal("hosted rules not applied")
	}
	for _, view := range []*cfg.Config{c, func() *cfg.Config { s := c.Snapshot(); return &s }()} {
		if !reflect.DeepEqual(view.HostedAvoidableDropped(), want) {
			t.Fatalf("config records %+v, want %+v", view.HostedAvoidableDropped(), want)
		}
		if w, n := view.AvoidableAdjustment(3345, 1328846); w != 0.5 || n != "weight 0.5 set by officers" {
			t.Fatalf("kept entry: %v %q", w, n)
		}
		if w, n := view.AvoidableAdjustment(3337, 1250494); w != 1 || n != "" {
			t.Fatalf("untouched ability: %v %q", w, n)
		}
	}
	// The record is a copy.
	c.HostedAvoidableDropped()[0].Reason = "changed"
	if c.HostedAvoidableDropped()[0].Reason != "unknown_avoidable_spell" {
		t.Fatal("dropped record is shared")
	}
	if got := hostedConfig(t, hostedFixture(t, "raid-prep-rules-v1.json")).HostedAvoidableDropped(); got != nil {
		t.Fatalf("legacy document records %+v", got)
	}
}

// A section whose own shape is wrong is dropped whole: the built-in policy
// scores and the officers' other rules still apply.
func TestHostedAvoidableSectionDropKeepsBuiltInPolicy(t *testing.T) {
	t.Parallel()
	plain := hostedConfig(t, hostedFixture(t, "raid-prep-rules-v1.json"))
	for section, want := range map[string]cfg.HostedRefusal{
		`{"enabled":"no","abilities":[],"progressBosses":[]}`: {Reason: "wrong_type", Path: "$.avoidable.enabled"},
		`null`: {Reason: "null_value", Path: "$.avoidable"},
		`{"enabled":false,"abilities":[],"progressBosses":[],"extra":1}`:             {Reason: "unknown_key", Path: "$.avoidable.extra"},
		`{"enabled":false,"enabled":false,"abilities":[],"progressBosses":[]}`:       {Reason: "duplicate_key", Path: "$.avoidable.enabled"},
		`{"enabled":false,"abilities":[],"progressBosses":[],"x":[1e9999]}`:          {Reason: "number_out_of_range", Path: "$.avoidable.x[0]"},
		`{"enabled":false,"abilities":{"encounterId":3345},"progressBosses":[3345]}`: {Reason: "wrong_type", Path: "$.avoidable.abilities"},
	} {
		t.Run(section, func(t *testing.T) {
			raw := avoidableDocument(t, section)
			doc, refused := readHosted(raw)
			if refused != nil {
				t.Fatalf("whole document refused: %+v", refused)
			}
			if doc.Avoidable != nil {
				t.Fatalf("malformed section kept: %+v", doc.Avoidable)
			}
			if len(doc.AvoidableDropped) == 0 || doc.AvoidableDropped[0] != want {
				t.Fatalf("dropped %+v, want first %+v", doc.AvoidableDropped, want)
			}
			c := hostedConfig(t, raw)
			if w, n := c.AvoidableAdjustment(3345, 1328846); w != 1 || n != "" {
				t.Fatalf("built-in policy not kept: %v %q", w, n)
			}
			if c.ConfigVersion() != plain.ConfigVersion() || !reflect.DeepEqual(c.PrepRules, plain.PrepRules) || !reflect.DeepEqual(c.Scoring, plain.Scoring) {
				t.Fatal("officers' other rules not applied as without the section")
			}
		})
	}
}

// A raw duplicate key or an overflowing number inside one entry drops that
// entry only.
func TestHostedAvoidableRawProblemDropsEntry(t *testing.T) {
	section := `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false,"enabled":true},{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":1e9999},{"encounterId":3337,"spellId":1250494,"enabled":false}],"progressBosses":[]}`
	doc, refused := readHosted(avoidableDocument(t, section))
	if refused != nil {
		t.Fatalf("whole document refused: %+v", refused)
	}
	want := []cfg.HostedRefusal{
		{Reason: "duplicate_key", Path: "$.avoidable.abilities[0].enabled"},
		{Reason: "number_out_of_range", Path: "$.avoidable.abilities[1].weight"},
	}
	if !reflect.DeepEqual(doc.AvoidableDropped, want) {
		t.Fatalf("dropped %+v, want %+v", doc.AvoidableDropped, want)
	}
	if len(doc.Avoidable.Abilities) != 1 || doc.Avoidable.Abilities[0] != (cfg.HostedAvoidableAbility{EncounterID: 3337, SpellID: 1250494, Weight: 1}) {
		t.Fatalf("kept %+v", doc.Avoidable.Abilities)
	}
}

// Leniency is for the avoidable section only: anything wrong elsewhere still
// refuses the document, and the refusal names only that.
func TestHostedAvoidableLeniencyIsSectionOnly(t *testing.T) {
	raw := editedGolden(t, func(d map[string]any) {
		d["schema"] = 2
		d["avoidable"] = json.RawMessage(`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1,"enabled":false}],"progressBosses":[]}`)
	})
	_, refused := readHosted(raw)
	if !reflect.DeepEqual(refused, []cfg.HostedRefusal{{Reason: "schema", Path: "$.schema"}}) {
		t.Fatalf("got %+v", refused)
	}
	if _, err := cfg.LoadHostedFS(shippedRules, raw); !errors.Is(err, cfg.ErrHostedRulesRefused) {
		t.Fatalf("loader: %v", err)
	}
	for _, bad := range []string{`{"schema":1,"avoidable":{"enabled":true,"abilities":[],"progressBosses":[]},"avoidable":{}}`, `{"schema":1,"avoidable":{"enabled":tru}}`} {
		if _, err := cfg.ReadHostedRules([]byte(bad)); err == nil {
			t.Fatalf("malformed document accepted: %s", bad)
		}
	}
}

// The document the site's editor wrote for Heaven's Wrath OFF (before the site
// dropped it from its vocabulary) loads: that entry is dropped and recorded,
// the officers' rules apply.
func TestHostedAvoidableSiteWrittenHeavenOffLoads(t *testing.T) {
	t.Parallel()
	raw := avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3337,"spellId":1250396,"enabled":false}],"progressBosses":[]}`)
	c, err := cfg.LoadHostedFS(shippedRules, raw)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if got := c.HostedAvoidableDropped(); !reflect.DeepEqual(got, []cfg.HostedRefusal{{Reason: "unknown_avoidable_spell", Path: "$.avoidable.abilities[0].spellId"}}) {
		t.Fatalf("dropped %+v", got)
	}
	if w, n := c.AvoidableAdjustment(3337, 1250494); w != 1 || n != "" {
		t.Fatalf("Wild Slash: %v %q", w, n)
	}
}
