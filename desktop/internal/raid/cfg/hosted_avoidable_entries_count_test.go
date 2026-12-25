package cfg_test

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The drop count is of entries, as WORKER.md and the desktop log say: an
// entry counts once however many refusals it has, a section dropped whole
// counts every entry it carried (at least 1), entries the bundle cannot apply
// add to it, and the count is never capped like the refusal record.
func TestHostedAvoidableDroppedEntryCount(t *testing.T) {
	t.Parallel()
	many := strings.TrimSuffix(strings.Repeat(`{"encounterId":3345,"spellId":1,"enabled":true},`, cfg.HostedRulesMaxRefusals+5), ",")
	for _, tc := range []struct {
		name, section     string
		entries, refusals int
	}{
		{"none", `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`, 0, 0},
		{"one entry two problems", `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false,"enabled":true,"note":"x"}],"progressBosses":[]}`, 1, 2},
		{"entry and boss", `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1}],"progressBosses":[1,3345]}`, 2, 2},
		{"section shape", `{"enabled":"yes","abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false},{"encounterId":3345,"spellId":1263738,"enabled":false}],"progressBosses":[3338]}`, 3, 1},
		{"empty section shape", `{"enabled":"yes","abilities":[],"progressBosses":[]}`, 1, 1},
		// buiden review (non-blocking): a repeated array's entries count too.
		{"duplicate abilities", `{"enabled":true,"abilities":[],"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false},{"encounterId":3345,"spellId":1263738,"enabled":false}],"progressBosses":[]}`, 2, 1},
		{"duplicate progress bosses", `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[3338],"progressBosses":[3345,3338]}`, 4, 1},
		{"over the record cap", `{"enabled":true,"abilities":[` + many + `],"progressBosses":[]}`, cfg.HostedRulesMaxRefusals + 5, cfg.HostedRulesMaxRefusals + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := cfg.LoadHostedFS(shippedRules, avoidableDocument(t, tc.section))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.HostedAvoidableDroppedEntries(); got != tc.entries {
				t.Errorf("entries %d, want %d (%+v)", got, tc.entries, c.HostedAvoidableDropped())
			}
			if got := len(c.HostedAvoidableDropped()); got != tc.refusals {
				t.Errorf("refusals %d, want %d (%+v)", got, tc.refusals, c.HostedAvoidableDropped())
			}
			if cp := c.Snapshot(); cp.HostedAvoidableDroppedEntries() != tc.entries {
				t.Errorf("snapshot entries %d", cp.HostedAvoidableDroppedEntries())
			}
		})
	}
}
