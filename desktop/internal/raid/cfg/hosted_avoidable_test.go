package cfg_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func avoidableDocument(t *testing.T, section string) []byte {
	t.Helper()
	return editedGolden(t, func(d map[string]any) { d["avoidable"] = json.RawMessage(section) })
}

func TestHostedAvoidableReader(t *testing.T) {
	for _, section := range []string{
		`{"enabled":true,"abilities":[],"progressBosses":[]}`,
		`{"enabled":false,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[478,3337,3338,3345]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5},{"encounterId":3337,"spellId":1250396,"enabled":true,"weight":1e0},{"encounterId":3345,"spellId":1298630,"enabled":false,"weight":0}],"progressBosses":[]}`,
	} {
		if _, err := cfg.ReadHostedRules(avoidableDocument(t, section)); err != nil {
			t.Fatalf("valid extension refused: %v", err)
		}
	}
}

func TestHostedAvoidableRefusals(t *testing.T) {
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
			_, got := readHosted(avoidableDocument(t, tc.section))
			want := []cfg.HostedRefusal{{Reason: tc.reason, Path: tc.path}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestHostedAvoidableRefusalOrder(t *testing.T) {
	section := `{"enabled":true,"abilities":[{"encounterId":999,"spellId":1,"enabled":true,"weight":2}],"progressBosses":[999,3337,3337]}`
	_, got := readHosted(avoidableDocument(t, section))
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
