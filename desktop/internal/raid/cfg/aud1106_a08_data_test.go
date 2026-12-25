package cfg_test

import (
	"bytes"
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"os"
	"testing"
)

// Damage IDs observed in the audit, never their warning/summon IDs. Boiling
// Water is the legacy exception: retained from the earlier bundle evidence.
func TestA08DamageIDsAndOfficerReaders(t *testing.T) {
	t.Parallel()
	const name = "encounters-enabled.json"
	root := "../../../../rules/raid/"
	embedded := "../../../raidrules/raid_rules/"
	raw, err := os.ReadFile(root + name)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := os.ReadFile(embedded + name)
	if err != nil || !bytes.Equal(raw, twin) {
		t.Fatalf("encounter twin differs: %v", err)
	}
	var data cfg.Encounters
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.Version == "1.5.0" || data.Version == "" {
		t.Errorf("missing encounter content bump: %q", data.Version)
	}
	ids := map[int64]int64{1250494: 3337, 1328846: 3345, 1315458: 3344, 1291088: 3339, 1313148: 3339, 1272606: 3340,
		1271414: 3341, 1306794: 3342, 1269877: 3349, 1295641: 3487, 1305053: 3490, 1304936: 3491}
	for _, enc := range data.Encounters {
		for _, m := range enc.Mechanics {
			if ids[m.Spell.ID] != enc.ID {
				t.Errorf("unreviewed damage ID %d on %d", m.Spell.ID, enc.ID)
			}
			delete(ids, m.Spell.ID)
		}
	}
	if len(ids) > 0 {
		t.Errorf("missing mechanics %v", ids)
	}
	// Both producers call LoadHostedFS, on the embedded and disk trees respectively.
	doc := avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3339,"spellId":1291088,"enabled":true,"weight":0.5},{"encounterId":3339,"spellId":1291080,"enabled":false},{"encounterId":99999,"spellId":123,"enabled":false},{"encounterId":3340,"spellId":1272606,"enabled":false}],"progressBosses":[3344,99999]}`)
	for _, dir := range []string{root, embedded} {
		c, err := cfg.LoadHostedFS(os.DirFS(dir), doc)
		if err != nil {
			t.Fatal(err)
		}
		drops := c.HostedAvoidableDropped()
		if c.HostedAvoidableDroppedEntries() != 3 || len(drops) != 3 || drops[0].Reason != "unknown_avoidable_spell" || drops[0].Path != "$.avoidable.abilities[1].spellId" || drops[1].Reason != "unknown_encounter" || drops[2].Path != "$.avoidable.progressBosses[1]" {
			t.Errorf("%s drops %v", dir, drops)
		}
		for _, tc := range []struct {
			enc, id int64
			want    float64
		}{{3339, 1291088, 0.5}, {3339, 1291080, 1}, {99999, 123, 1}, {3340, 1272606, 0}, {3344, 1315458, 0}, {3339, 1313148, 1}} {
			if w, _ := c.AvoidableAdjustment(tc.enc, tc.id); w != tc.want {
				t.Errorf("%s %+v got %v", dir, tc, w)
			}
		}
	}
}
