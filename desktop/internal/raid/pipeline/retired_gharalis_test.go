package pipeline

// Test fixtures for the two retired Gharalis (3345) mechanics, Rotting Spit
// (pool stay rule) and Reeking Miasma (carrier rule). The shipped rules no
// longer carry either, and the officer vocabulary no longer lists their pairs,
// so a test of the pool rule, the carrier rule or an officer weight on them
// loads the rules from an in-memory copy whose 3345 entry is the retired one
// (cfg/testdata/retired-gharalis-3345.json), optionally with its spell ids
// moved so that the mechanic under test sits on a listed pair.
//
// Rules are loaded from a copy, never edited after Load: a loaded Config
// answers lookups from its private snapshot, so a change to
// c.Encounters.Encounters would not be seen by Encounter.

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"strconv"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The 3345 spell ids of the retired entry.
const (
	retiredSpit   int64 = 1263738 // Rotting Spit (pool stay rule), retired
	retiredMiasma int64 = 1298630 // Reeking Miasma (carrier rule), retired
	listedWater   int64 = 1328846 // Boiling Water: the only 3345 pair the officer vocabulary still lists
)

// spitOnWater moves Rotting Spit onto the listed pair {3345,1328846} and
// Boiling Water onto Rotting Spit's old id, so an officer weight reaches the
// pool mechanic. Names, rules and numbers are unchanged.
var spitOnWater = map[int64]int64{retiredSpit: listedWater, listedWater: retiredSpit}

// miasmaOnWater moves Reeking Miasma (the carrier) onto the listed pair
// {3345,1328846} and Boiling Water onto Reeking Miasma's old id, so an officer
// weight reaches the carrier mechanic. The carrier aura stays 1298627.
var miasmaOnWater = map[int64]int64{retiredMiasma: listedWater, listedWater: retiredMiasma}

// retiredGharalis is the retired 3345 entry with every mechanic spell id
// (spell.id and carrier_spell_ids) moved by respell (nil: as retired).
func retiredGharalis(t *testing.T, respell map[int64]int64) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../cfg/testdata/retired-gharalis-3345.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Encounter map[string]any `json:"encounter"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Encounter == nil {
		t.Fatal("retired-gharalis-3345.json: no encounter")
	}
	move := func(v any) any {
		n, err := v.(json.Number).Int64()
		if err != nil {
			t.Fatal(err)
		}
		if to, ok := respell[n]; ok {
			n = to
		}
		return json.Number(strconv.FormatInt(n, 10))
	}
	for _, m := range doc.Encounter["mechanics"].([]any) {
		mech := m.(map[string]any)
		spell := mech["spell"].(map[string]any)
		spell["id"] = move(spell["id"])
		if ids, ok := mech["carrier_spell_ids"].([]any); ok {
			for i := range ids {
				ids[i] = move(ids[i])
			}
		}
	}
	return doc.Encounter
}

// gharalisRules is a copy of the shipped rules/raid whose encounter 3345 is
// enc. In the data state before the retirement, enc == retiredGharalis(t, nil)
// is the shipped entry itself.
func gharalisRules(t *testing.T, enc map[string]any) fs.FS {
	t.Helper()
	root := os.DirFS("../../../../rules/raid")
	m := fstest.MapFS{}
	entries, err := fs.ReadDir(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := fs.ReadFile(root, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		m[e.Name()] = &fstest.MapFile{Data: b}
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(m["encounters-enabled.json"].Data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	encs := doc["encounters"].([]any)
	found := false
	for i, e := range encs {
		if e.(map[string]any)["id"].(json.Number).String() == "3345" {
			encs[i], found = enc, true
		}
	}
	if !found {
		t.Fatal("encounters-enabled.json: no encounter 3345")
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	m["encounters-enabled.json"] = &fstest.MapFile{Data: b}
	return m
}

// retiredConfig is testConfig (built-in rules, no officer document) with the
// retired 3345 entry swapped in.
func retiredConfig(t *testing.T) cfg.Config {
	t.Helper()
	c, err := cfg.LoadFS(gharalisRules(t, retiredGharalis(t, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return *c
}

// gharalisHosted is proxy198Config over the rules whose 3345 entry is the
// retired one with its spell ids moved by respell.
func gharalisHosted(t *testing.T, section string, respell map[int64]int64) cfg.Config {
	t.Helper()
	return hostedConfigFS(t, gharalisRules(t, retiredGharalis(t, respell)), section)
}

// gharalisSpell is the spell id of c's 3345 mechanic named name. A missing
// mechanic fails the test: a probe on it would otherwise pass vacuously.
func gharalisSpell(t *testing.T, c cfg.Config, name string) int64 {
	t.Helper()
	if e, ok := c.Encounter(3345); ok {
		for _, m := range e.Mechanics {
			if m.Spell.Name == name {
				return m.Spell.ID
			}
		}
	}
	t.Fatalf("rules carry no Gharalis mechanic %q", name)
	return 0
}

// spellHits and spellDamage are the admitted per-ability evidence keys.
func spellHits(id int64) string   { return "avoidable_spell_" + strconv.FormatInt(id, 10) + "_hits" }
func spellDamage(id int64) string { return "avoidable_spell_" + strconv.FormatInt(id, 10) + "_damage" }

// weightSection is an officer avoidable section with one 3345 ability weight.
func weightSection(spell int64, w string) string {
	return `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":` + strconv.FormatInt(spell, 10) + `,"enabled":true,"weight":` + w + `}],"progressBosses":[]}`
}
