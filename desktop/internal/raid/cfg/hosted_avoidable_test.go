package cfg_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func avoidableDocument(t *testing.T, section string) []byte {
	t.Helper()
	return editedGolden(t, func(d map[string]any) { d["avoidable"] = json.RawMessage(section) })
}

func TestHostedAvoidableSharedSiteFixture(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/hosted-rules/raid-rules-avoidable-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != "441396ec5ed5e035701f93086bebed70d0ea505bb097bbf83c5f12aa442c0b50" {
		t.Fatal("shared site fixture bytes changed")
	}
	var fixture struct {
		Cases []struct {
			Name, Section string
			Refusals      []cfg.HostedRefusal
		}
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) != 33 {
		t.Fatal("shared case inventory changed")
	}
	base, err := cfg.ReadHostedRules(hostedFixture(t, "raid-prep-rules-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	// What the site's save refuses in the section is exactly what the app
	// drops from it, reason and path in order; the rest of the document is
	// read as if the section were not there.
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			doc, refused := readHosted(avoidableDocument(t, tc.Section))
			if refused != nil {
				t.Fatalf("whole document refused over the avoidable section: %+v", refused)
			}
			if !slices.Equal(doc.AvoidableDropped, tc.Refusals) {
				t.Fatalf("dropped %+v, want %+v", doc.AvoidableDropped, tc.Refusals)
			}
			if doc.Revision != base.Revision || len(doc.Catalogue) != len(base.Catalogue) || !reflect.DeepEqual(doc.Specs, base.Specs) {
				t.Fatal("the rest of the document was not kept")
			}
		})
	}
}

func TestHostedAvoidableReader(t *testing.T) {
	for _, section := range []string{
		`{"enabled":true,"abilities":[],"progressBosses":[]}`,
		`{"enabled":false,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[478,3337,3338,3345]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5},{"encounterId":3337,"spellId":1250494,"enabled":true,"weight":1e0},{"encounterId":3345,"spellId":1298630,"enabled":false,"weight":0}],"progressBosses":[]}`,
	} {
		if _, err := cfg.ReadHostedRules(avoidableDocument(t, section)); err != nil {
			t.Fatalf("valid extension refused: %v", err)
		}
	}
}

// Each refusal drops only its entry (or, for the section's own shape, the
// section); the document is kept.
func TestHostedAvoidableDroppedEntries(t *testing.T) {
	for _, tc := range []struct{ section, reason, path string }{
		{`null`, "null_value", "$.avoidable"},
		{`[]`, "wrong_type", "$.avoidable"},
		{`{"enabled":true,"abilities":[]}`, "missing_key", "$.avoidable.progressBosses"},
		{`{"enabled":true,"abilities":[],"progressBosses":[],"extra":true}`, "unknown_key", "$.avoidable.extra"},
		{`{"enabled":1,"abilities":[],"progressBosses":[]}`, "wrong_type", "$.avoidable.enabled"},
		{`{"enabled":true,"abilities":{},"progressBosses":[]}`, "wrong_type", "$.avoidable.abilities"},
		{`{"enabled":true,"abilities":[],"progressBosses":null}`, "null_value", "$.avoidable.progressBosses"},
		{`{"enabled":true,"abilities":[],"progressBosses":[999]}`, "unknown_encounter", "$.avoidable.progressBosses[0]"},
		{`{"enabled":true,"abilities":[],"progressBosses":[3337,3337]}`, "duplicate_progress_boss", "$.avoidable.progressBosses[1]"},
		{`{"enabled":true,"abilities":[],"progressBosses":[3337.0]}`, "wrong_type", "$.avoidable.progressBosses[0]"},
		{`{"enabled":true,"abilities":[{"encounterId":999,"spellId":1328846,"enabled":true}],"progressBosses":[]}`, "unknown_encounter", "$.avoidable.abilities[0].encounterId"},
		{`{"enabled":true,"abilities":[{"encounterId":3337,"spellId":1328846,"enabled":true}],"progressBosses":[]}`, "unknown_avoidable_spell", "$.avoidable.abilities[0].spellId"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1,"enabled":true}],"progressBosses":[]}`, "unknown_avoidable_spell", "$.avoidable.abilities[0].spellId"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true},{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`, "duplicate_avoidable_ability", "$.avoidable.abilities[1].spellId"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846}],"progressBosses":[]}`, "missing_key", "$.avoidable.abilities[0].enabled"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":null}],"progressBosses":[]}`, "null_value", "$.avoidable.abilities[0].weight"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":"0.5"}],"progressBosses":[]}`, "wrong_type", "$.avoidable.abilities[0].weight"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":-0.001}],"progressBosses":[]}`, "avoidable_weight", "$.avoidable.abilities[0].weight"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":1.001}],"progressBosses":[]}`, "avoidable_weight", "$.avoidable.abilities[0].weight"},
	} {
		t.Run(tc.reason+tc.path+tc.section, func(t *testing.T) {
			doc, refused := readHosted(avoidableDocument(t, tc.section))
			if refused != nil {
				t.Fatalf("whole document refused: %+v", refused)
			}
			want := []cfg.HostedRefusal{{Reason: tc.reason, Path: tc.path}}
			if !reflect.DeepEqual(doc.AvoidableDropped, want) {
				t.Fatalf("dropped %+v, want %+v", doc.AvoidableDropped, want)
			}
		})
	}
}

func TestHostedAvoidableDroppedOrder(t *testing.T) {
	section := `{"enabled":true,"abilities":[{"encounterId":999,"spellId":1,"enabled":true,"weight":2}],"progressBosses":[999,3337,3337]}`
	doc, refused := readHosted(avoidableDocument(t, section))
	if refused != nil {
		t.Fatalf("whole document refused: %+v", refused)
	}
	got := doc.AvoidableDropped
	want := []cfg.HostedRefusal{
		{Reason: "unknown_encounter", Path: "$.avoidable.abilities[0].encounterId"},
		{Reason: "avoidable_weight", Path: "$.avoidable.abilities[0].weight"},
		{Reason: "unknown_encounter", Path: "$.avoidable.progressBosses[0]"},
		{Reason: "duplicate_progress_boss", Path: "$.avoidable.progressBosses[2]"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
