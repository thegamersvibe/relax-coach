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

// buiden review (non-blocking): a dropped entry's key path is bounded and
// escaped before the log prints it. A 30,000-character key with a newline,
// and a short one, give one bounded log line, never a second, forged one.
func TestHostedAvoidableDroppedPathIsBoundedAndEscaped(t *testing.T) {
	var d map[string]any
	if err := json.Unmarshal(rulesGolden(t), &d); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("k", 30000) + "\n2026/12/14 00:00:00 hosted raid rules: forged line"
	entry, err := json.Marshal(map[string]any{"encounterId": 3345, "spellId": 1263738, "enabled": false, key: 1})
	if err != nil {
		t.Fatal(err)
	}
	short, err := json.Marshal(map[string]any{"encounterId": 3345, "spellId": 1263738, "enabled": false, "x\n2026/12/14 00:00:00 hosted raid rules: forged line": 1})
	if err != nil {
		t.Fatal(err)
	}
	d["avoidable"] = json.RawMessage(`{"enabled":true,"abilities":[` + string(entry) + `,` + string(short) + `,{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := StoreHostedRules(dir, raw); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	log.SetOutput(os.Stderr)
	if err != nil || c.RulesSource().Revision != 3 {
		t.Fatalf("config: %+v, %v", c.RulesSource(), err)
	}
	got := logs.String()
	if n := strings.Count(got, "\n"); n != 1 || len(got) > 1024 || strings.Contains(got, "\n2026/12/14 00:00:00 hosted raid rules: forged") {
		t.Fatalf("%d log lines, %d bytes: %.300q", n, len(got), got)
	}
	if !strings.Contains(got, "2 officer avoidable entries not applied (unknown_key at $.avoidable.abilities[0].kkkk") {
		t.Fatalf("log %.300q", got)
	}
	if !strings.Contains(got, `unknown_key at $.avoidable.abilities[1].x\n2026/12/14`) {
		t.Fatalf("short key not escaped: %.300q", got[len(got)-200:])
	}
}
