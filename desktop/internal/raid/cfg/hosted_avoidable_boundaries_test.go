package cfg_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestHostedAvoidableDropRecordCap(t *testing.T) {
	t.Parallel()
	bosses := strings.TrimSuffix(strings.Repeat("999,", cfg.HostedRulesMaxRefusals+2), ",")
	raw := avoidableDocument(t, `{"enabled":true,"abilities":[],"progressBosses":[`+bosses+`]}`)
	c := hostedConfig(t, raw)
	dropped := c.HostedAvoidableDropped()
	if len(dropped) != cfg.HostedRulesMaxRefusals+1 {
		t.Fatalf("drop record length %d", len(dropped))
	}
	for i, got := range dropped[:cfg.HostedRulesMaxRefusals] {
		want := cfg.HostedRefusal{Reason: "unknown_encounter", Path: fmt.Sprintf("$.avoidable.progressBosses[%d]", i)}
		if got != want {
			t.Fatalf("entry %d: %+v, want %+v", i, got, want)
		}
	}
	if got := dropped[cfg.HostedRulesMaxRefusals]; got != (cfg.HostedRefusal{Reason: "too_many_refusals", Path: "$.avoidable"}) {
		t.Fatalf("missing truncation marker: %+v", got)
	}
}

func TestHostedAvoidableNestedRawProblemsStayStrict(t *testing.T) {
	base := strings.TrimSpace(string(hostedFixture(t, "raid-prep-rules-v1.json")))
	for _, tc := range []struct {
		extra, reason, path string
	}{
		{`"extra":{"avoidable":{"x":1,"x":2}}`, "duplicate_key", "$.extra.avoidable.x"},
		{`"extra":{"avoidable":{"x":1e9999}}`, "number_out_of_range", "$.extra.avoidable.x"},
		{`"extra":1e9999`, "number_out_of_range", "$.extra"},
	} {
		t.Run(tc.path+tc.reason, func(t *testing.T) {
			raw := []byte(strings.TrimSuffix(base, "}") + "," + tc.extra + "}")
			_, refused := readHosted(raw)
			want := []cfg.HostedRefusal{{Reason: tc.reason, Path: tc.path}}
			if !reflect.DeepEqual(refused, want) {
				t.Fatalf("raw error outside top-level policy: %+v, want %+v", refused, want)
			}
		})
	}
}
