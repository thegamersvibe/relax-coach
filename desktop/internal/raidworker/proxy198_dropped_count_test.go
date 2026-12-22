package raidworker

// buiden-proxy repro (PR #198): docs/raid/WORKER.md says the score_config
// note avoidable_dropped:<n> means "n officer avoidable entries not applied",
// and the desktop log says "<n> officer avoidable entries not applied". n is
// len(HostedAvoidableDropped()), a count of refusals, not of entries.

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func proxy198Doc(t *testing.T, section string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../raid/cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["avoidable"] = json.RawMessage(section)
	if raw, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestProxy198AvoidableDroppedCountsEntries(t *testing.T) {
	root := os.DirFS("../../../rules/raid")
	for _, tc := range []struct {
		name, section string
		entries       int
	}{
		// One ability entry, two problems (a raw duplicate key and an unknown key).
		// The second entry is a clean pair from the officer vocabulary, so it is applied.
		{"one entry two problems", `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false,"enabled":true,"note":"x"},{"encounterId":3340,"spellId":1272606,"enabled":false}],"progressBosses":[]}`, 1},
		// Section dropped whole: every entry (2 abilities, 1 progress boss) is not applied.
		{"section shape", `{"enabled":"yes","abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false},{"encounterId":3340,"spellId":1272606,"enabled":false}],"progressBosses":[3338]}`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := proxy198Doc(t, tc.section)
			c, err := cfg.LoadHostedFS(root, raw)
			if err != nil {
				t.Fatal(err)
			}
			var rev struct {
				Revision int64 `json:"revision"`
			}
			_ = json.Unmarshal(raw, &rev)
			_, note, err := applyScoreConfig(root, &configDoc{Revision: rev.Revision, SHA256: digest(raw), Body: raw}, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := "avoidable_dropped:" + strconv.Itoa(tc.entries)
			if !slices.Contains(note.Notes, want) {
				t.Errorf("note %v, want %s (refusals recorded: %v)", note.Notes, want, c.HostedAvoidableDropped())
			}
		})
	}
}
