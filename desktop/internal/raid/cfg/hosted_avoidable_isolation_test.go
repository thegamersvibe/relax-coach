package cfg_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// goldenWith appends raw members after the golden document's own, so their
// order (and repeats) survive.
func goldenWith(t *testing.T, members string) []byte {
	t.Helper()
	base := strings.TrimSpace(string(hostedFixture(t, "raid-prep-rules-v1.json")))
	return []byte(strings.TrimSuffix(base, "}") + "," + members + "}")
}

// Leniency ends with the avoidable value: a key repeated at the top level
// after it is refused like anywhere else in the document.
func TestHostedAvoidableLeniencyEndsAfterSection(t *testing.T) {
	for _, tc := range []struct{ name, members, path string }{
		{"another key", `"avoidable":{"enabled":true,"abilities":[],"progressBosses":[]},"revision":2`, "$.revision"},
		{"the section again", `"avoidable":{"enabled":true,"abilities":[],"progressBosses":[]},"avoidable":{"enabled":true,"abilities":[],"progressBosses":[]}`, "$.avoidable"},
		{"after a bad entry", `"avoidable":{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"enabled":true}],"progressBosses":[]},"revision":2`, "$.revision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, refused := readHosted(goldenWith(t, tc.members))
			if want := []cfg.HostedRefusal{{Reason: "duplicate_key", Path: tc.path}}; !reflect.DeepEqual(refused, want) {
				t.Fatalf("got %+v, want %+v", refused, want)
			}
		})
	}
}

// Not every raw problem inside an entry is isolated: an unpaired surrogate or
// a value deeper than maxDepth refuses the whole document, as anywhere else.
func TestHostedAvoidableSurrogateOrDepthInEntryRefusesDocument(t *testing.T) {
	deep := strings.Repeat("[", 17) + strings.Repeat("]", 17)
	for _, tc := range []struct{ extra, reason string }{
		{`"x":"\ud800"`, "invalid_string"},
		{`"x":` + deep, "too_deep"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			raw := goldenWith(t, `"avoidable":{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,`+tc.extra+`}],"progressBosses":[]}`)
			_, refused := readHosted(raw)
			if len(refused) != 1 || refused[0].Reason != tc.reason || !strings.HasPrefix(refused[0].Path, "$.avoidable.abilities[0].x") {
				t.Fatalf("got %+v, want one %s refusal in the entry", refused, tc.reason)
			}
		})
	}
}

// Fail-closed and the site's own order: an entry with a bad weight still
// claims its boss and ability, so a later entry for the same pair is listed
// as a duplicate, exactly as the site's save lists both (raidRules.ts adds
// the pair before it checks the weight). Neither entry applies.
func TestHostedAvoidableBadWeightClaimsPair(t *testing.T) {
	doc, refused := readHosted(avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":2},{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`))
	if refused != nil {
		t.Fatalf("whole document refused: %+v", refused)
	}
	want := []cfg.HostedRefusal{
		{Reason: "avoidable_weight", Path: "$.avoidable.abilities[0].weight"},
		{Reason: "duplicate_avoidable_ability", Path: "$.avoidable.abilities[1].spellId"},
	}
	if !reflect.DeepEqual(doc.AvoidableDropped, want) {
		t.Fatalf("dropped %+v, want %+v", doc.AvoidableDropped, want)
	}
	if doc.Avoidable == nil || len(doc.Avoidable.Abilities) != 0 {
		t.Fatalf("applied %+v, want no ability", doc.Avoidable)
	}
}

// Storing stops inside an entry once its refusals can no longer be listed,
// never across entries: a later entry whose only problem is a repeated key
// is still dropped, and the record is what it always was.
func TestHostedAvoidableBoundedRefusalsStayPerEntry(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat("1e999,", cfg.HostedRulesMaxRefusals+10), ",")
	section := `{"enabled":true,"abilities":[` +
		`{"encounterId":3345,"spellId":1328846,"enabled":true,"x":[` + many + `]},` +
		`{"encounterId":3345,"spellId":1298630,"enabled":true,"enabled":true},` +
		`{"encounterId":3337,"spellId":1250494,"enabled":true}],"progressBosses":[]}`
	doc, refused := readHosted(avoidableDocument(t, section))
	if refused != nil {
		t.Fatalf("whole document refused: %+v", refused)
	}
	if doc.Avoidable == nil || len(doc.Avoidable.Abilities) != 1 || doc.Avoidable.Abilities[0].SpellID != 1250494 {
		t.Fatalf("applied %+v, want only the third entry", doc.Avoidable)
	}
	if len(doc.AvoidableDropped) != cfg.HostedRulesMaxRefusals+1 {
		t.Fatalf("drop record length %d", len(doc.AvoidableDropped))
	}
	for i, got := range doc.AvoidableDropped[:cfg.HostedRulesMaxRefusals] {
		if want := (cfg.HostedRefusal{Reason: "number_out_of_range", Path: fmt.Sprintf("$.avoidable.abilities[0].x[%d]", i)}); got != want {
			t.Fatalf("entry %d: %+v, want %+v", i, got, want)
		}
	}
}
