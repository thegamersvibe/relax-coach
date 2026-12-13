package raidrules

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A downloaded document with one avoidable entry this app cannot apply is
// kept (never "refused; kept the cached copy"): the entry is dropped, the
// officers' rules score, and the log says which entry and why.
func TestHostedRulesStoreKeepsDocumentOverOneAvoidableEntry(t *testing.T) {
	var d map[string]any
	if err := json.Unmarshal(rulesGolden(t), &d); err != nil {
		t.Fatal(err)
	}
	d["avoidable"] = json.RawMessage(`{"enabled":true,"abilities":[{"encounterId":3337,"spellId":1250396,"enabled":false},{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	revision, err := StoreHostedRules(dir, raw)
	if err != nil || revision != 3 {
		t.Fatalf("store: revision %d, %v", revision, err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	log.SetOutput(os.Stderr)
	if err != nil || !c.RulesSource().Hosted || c.RulesSource().Revision != 3 {
		t.Fatalf("config: %+v, %v", c.RulesSource(), err)
	}
	if w, n := c.AvoidableAdjustment(3345, 1328846); w != 0.5 || n != "weight 0.5 set by officers" {
		t.Fatalf("kept entry: %v %q", w, n)
	}
	if got := logs.String(); !strings.Contains(got, "hosted raid rules revision 3: officer avoidable entries not applied, 1 refusal (unknown_avoidable_spell at $.avoidable.abilities[0].spellId)") {
		t.Fatalf("log %q", got)
	}
}
