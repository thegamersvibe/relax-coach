package pipeline

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The officer section names no ability (global off); the per-ability lines
// need the retired Gharalis entry, which carries Rotting Spit and Reeking
// Miasma.
func TestOfficerAvoidableEvidenceView(t *testing.T) {
	raw, err := os.ReadFile("../cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["avoidable"] = json.RawMessage(`{"enabled":false,"abilities":[],"progressBosses":[]}`)
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadHostedFS(gharalisRules(t, retiredGharalis(t, nil)), raw)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{"officer_avoidable_damage.1263738": 1234567, "officer_avoidable_damage.1328846": 2345678, "officer_carrier_hits.1298630": 12}
	n := model.NightScore{Fights: []model.FightScore{{FightID: "fixture", Parts: []model.Part{{Name: "mechanics", Evidence: model.Evidence{Text: "bounded summary", Counts: counts}}}}}}
	views, _ := PlayerEvidence(n, []model.Fight{{ID: "fixture", EncounterID: 3345}}, c.Snapshot())
	data, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Rotting Spit: turned off by officers (global); 1234567 damage excluded.", "Boiling Water: turned off by officers (global); 2345678 damage excluded.", "Reeking Miasma: turned off by officers (global); 12 splash hits excluded."} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("full per-ability evidence missing: %q", want)
		}
	}
}
