package score_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// twinMechanicRules is the shipped rule set with Boiling Water (3345,
// 1328846) listed twice under different mechanic ids: both admit every hit.
func twinMechanicRules(t *testing.T) fs.FS {
	t.Helper()
	root := os.DirFS("../../../../rules/raid")
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := fs.ReadFile(root, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = &fstest.MapFile{Data: b}
	}
	var doc map[string]any
	if err := json.Unmarshal(files["encounters-enabled.json"].Data, &doc); err != nil {
		t.Fatal(err)
	}
	twinned := false
	for _, e := range doc["encounters"].([]any) {
		enc := e.(map[string]any)
		if enc["id"].(float64) != 3345 {
			continue
		}
		mechs := enc["mechanics"].([]any)
		for _, m := range mechs {
			mech := m.(map[string]any)
			if mech["spell"].(map[string]any)["id"].(float64) != 1328846 {
				continue
			}
			twin := map[string]any{}
			for k, v := range mech {
				twin[k] = v
			}
			twin["id"] = mech["id"].(string) + "-twin"
			enc["mechanics"] = append(mechs, twin)
			twinned = true
			break
		}
	}
	if !twinned {
		t.Fatal("no Boiling Water mechanic in encounter 3345")
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files["encounters-enabled.json"] = &fstest.MapFile{Data: b}
	return files
}

func twinMechanicConfig(t *testing.T, section string) cfg.Config {
	t.Helper()
	raw, err := os.ReadFile("../cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if section != "" {
		doc["avoidable"] = json.RawMessage(section)
	}
	raw, _ = json.Marshal(doc)
	c, err := cfg.LoadHostedFS(twinMechanicRules(t), raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// Two mechanics on one spell that both admit the same hit: the classification
// count holds that hit once, equal to the built-in per-spell count (the union
// of admitted hits), never once per mechanic and never only the last one's.
func TestOfficerAvoidableDuplicateSpellCountsAHitOnce(t *testing.T) {
	f := officerWaterFight()
	a := f.Players[0]
	builtIn := avoidableCounts(t, f, twinMechanicConfig(t, ""), a).Evidence.Counts
	if builtIn["avoidable_spell_1328846_hits"] != 1 || builtIn["avoidable_spell_1328846_damage"] != 30000 {
		t.Fatalf("control: built-in counts the hit once: %+v", builtIn)
	}
	for _, section := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`,
		`{"enabled":false,"abilities":[],"progressBosses":[]}`,
	} {
		got := avoidableCounts(t, f, twinMechanicConfig(t, section), a).Evidence.Counts
		if got["officer_avoidable_hits.1328846"] != builtIn["avoidable_spell_1328846_hits"] ||
			got["officer_avoidable_damage.1328846"] != builtIn["avoidable_spell_1328846_damage"] {
			t.Errorf("%s: classification %d hits / %d damage, built-in %d / %d", section,
				got["officer_avoidable_hits.1328846"], got["officer_avoidable_damage.1328846"],
				builtIn["avoidable_spell_1328846_hits"], builtIn["avoidable_spell_1328846_damage"])
		}
	}
}
