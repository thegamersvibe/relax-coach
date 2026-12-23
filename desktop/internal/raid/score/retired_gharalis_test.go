package score_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The shipped rules no longer carry the Gharalis (3345) Rotting Spit pool
// stay rule or the Reeking Miasma carrier rule. The tests of those engine
// rules read the retired 3345 entry, kept verbatim in cfg testdata. With the
// old shipped rules the swap is a no-op.
const (
	retiredGharalisFile = "../cfg/testdata/retired-gharalis-3345.json"
	rulesDir            = "../../../../rules/raid"

	gharalisPoolID    = "hyjal-gharalis-rotting-spit-pool"
	gharalisWaterID   = "hyjal-gharalis-boiling-water"
	gharalisCarrierID = "hyjal-gharalis-reeking-miasma"

	// listedGharalisSpell is the one 3345 spell the officer vocabulary
	// (cfg/hosted-rules.json avoidableAbilities) still lists: an officer
	// entry naming another 3345 spell is dropped as unknown_avoidable_spell.
	listedGharalisSpell int64 = 1328846
)

// gharalisVariant edits the retired 3345 mechanic list (decoded JSON, in
// file order) for one test rule set.
type gharalisVariant func(t *testing.T, mechanics []map[string]any) []map[string]any

// retiredGharalis is the retired entry unchanged: pool, water and carrier.
func retiredGharalis(_ *testing.T, mechanics []map[string]any) []map[string]any { return mechanics }

// gharalisWithoutPool is the retired entry less the pool: Boiling Water is
// its only per-spell damage ability, so switching the one listed pair off
// switches every per-spell ability off and leaves the carrier alone.
func gharalisWithoutPool(_ *testing.T, mechanics []map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range mechanics {
		if m["id"] != gharalisPoolID {
			out = append(out, m)
		}
	}
	return out
}

// gharalisCarrierOnListed moves the carrier onto the listed spell 1328846
// (still labelled Reeking Miasma) and Boiling Water onto the retired pulse id
// 1298630, so an officer entry can switch the carrier alone while the water
// keeps its built-in charge. A spell id carries one name in a bundle, so the
// two ids trade places.
func gharalisCarrierOnListed(t *testing.T, mechanics []map[string]any) []map[string]any {
	water, carrier := gharalisMechanic(t, mechanics, gharalisWaterID), gharalisMechanic(t, mechanics, gharalisCarrierID)
	waterSpell, carrierSpell := water["spell"].(map[string]any), carrier["spell"].(map[string]any)
	waterSpell["id"], carrierSpell["id"] = carrierSpell["id"], float64(listedGharalisSpell)
	carrier["carrier_spell_ids"] = []any{float64(listedGharalisSpell)}
	return mechanics
}

// gharalisCarrierWithWater puts the carrier's splash on the listed spell
// 1328846 beside Boiling Water: one officer entry then names the carrier and
// the water together. The shared id takes the water's name.
func gharalisCarrierWithWater(t *testing.T, mechanics []map[string]any) []map[string]any {
	water, carrier := gharalisMechanic(t, mechanics, gharalisWaterID), gharalisMechanic(t, mechanics, gharalisCarrierID)
	spell := map[string]any{}
	for k, v := range water["spell"].(map[string]any) {
		spell[k] = v
	}
	carrier["spell"] = spell
	carrier["carrier_spell_ids"] = []any{float64(listedGharalisSpell)}
	return mechanics
}

// gharalisPoolOnListed moves the pool stay rule onto the listed spell
// 1328846 (labelled Rotting Spit; Boiling Water, the id's other name, is
// left out), so officer entries can name the pool.
func gharalisPoolOnListed(t *testing.T, mechanics []map[string]any) []map[string]any {
	pool := gharalisMechanic(t, mechanics, gharalisPoolID)
	pool["spell"].(map[string]any)["id"] = float64(listedGharalisSpell)
	var out []map[string]any
	for _, m := range mechanics {
		if m["id"] != gharalisWaterID {
			out = append(out, m)
		}
	}
	return out
}

func gharalisMechanic(t *testing.T, mechanics []map[string]any, id string) map[string]any {
	t.Helper()
	for _, m := range mechanics {
		if m["id"] == id {
			return m
		}
	}
	t.Fatalf("retired 3345 entry has no mechanic %s", id)
	return nil
}

// shippedRulesFS is an in-memory copy of the shipped rules directory.
func shippedRulesFS(t *testing.T) fstest.MapFS {
	t.Helper()
	root := os.DirFS(rulesDir)
	files := fstest.MapFS{}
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
		files[e.Name()] = &fstest.MapFile{Data: b}
	}
	return files
}

// gharalisRules is the shipped rules with encounter 3345 replaced by the
// retired entry, its mechanics edited by variant.
func gharalisRules(t *testing.T, variant gharalisVariant) fstest.MapFS {
	t.Helper()
	raw, err := os.ReadFile(retiredGharalisFile)
	if err != nil {
		t.Fatal(err)
	}
	var retired struct {
		Encounter map[string]any `json:"encounter"`
	}
	if err := json.Unmarshal(raw, &retired); err != nil {
		t.Fatal(err)
	}
	var mechanics []map[string]any
	for _, m := range retired.Encounter["mechanics"].([]any) {
		mechanics = append(mechanics, m.(map[string]any))
	}
	edited := []any{}
	for _, m := range variant(t, mechanics) {
		edited = append(edited, m)
	}
	retired.Encounter["mechanics"] = edited
	files := shippedRulesFS(t)
	var doc map[string]any
	if err := json.Unmarshal(files["encounters-enabled.json"].Data, &doc); err != nil {
		t.Fatal(err)
	}
	replaced := false
	for i, e := range doc["encounters"].([]any) {
		if e.(map[string]any)["id"].(float64) == 3345 {
			doc["encounters"].([]any)[i] = retired.Encounter
			replaced = true
		}
	}
	if !replaced {
		t.Fatal("shipped rules have no encounter 3345")
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files["encounters-enabled.json"] = &fstest.MapFile{Data: b}
	return files
}

// retiredGharalisRule is the validated retired 3345 entry (loaded once).
var retiredGharalisRule struct {
	once sync.Once
	rule cfg.EncounterRule
	err  error
}

// withRetiredGharalis is c with encounter 3345 replaced by the retired entry
// (pool, water, carrier): the shipped rules for every other encounter.
func withRetiredGharalis(t *testing.T, c cfg.Config) cfg.Config {
	t.Helper()
	r := &retiredGharalisRule
	r.once.Do(func() {
		r.err = errors.New("retired 3345 entry not loaded") // kept if gharalisRules stops the test
		loaded, err := cfg.LoadFS(gharalisRules(t, retiredGharalis))
		if err != nil {
			r.err = err
			return
		}
		var ok bool
		if r.rule, ok = loaded.Encounter(3345); !ok {
			r.err = errors.New("retired rules have no encounter 3345")
			return
		}
		r.err = nil
	})
	if r.err != nil {
		t.Fatal(r.err)
	}
	snapshot := c.Snapshot()
	for i := range snapshot.Encounters.Encounters {
		if snapshot.Encounters.Encounters[i].ID == 3345 {
			// Encounter returns a detached copy: a test's edit stays its own.
			rule, _ := (&cfg.Config{Encounters: cfg.Encounters{Encounters: []cfg.EncounterRule{r.rule}}}).Encounter(3345)
			snapshot.Encounters.Encounters[i] = rule
			return snapshot
		}
	}
	t.Fatal("config has no encounter 3345")
	return snapshot
}

// hostedConfig lays the officer document (the hosted testdata document with
// its avoidable section set to section, when given) over files.
func hostedConfig(t *testing.T, files fs.FS, section string) cfg.Config {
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
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadHostedFS(files, raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// gharalisOfficerConfig is hostedConfig over the shipped rules with the
// retired 3345 entry edited by variant.
func gharalisOfficerConfig(t *testing.T, variant gharalisVariant, section string) cfg.Config {
	t.Helper()
	c := hostedConfig(t, gharalisRules(t, variant), section)
	requireNoDroppedEntry(t, c)
	return c
}

// requireNoDroppedEntry fails when the officer reader dropped an entry: a
// re-pinned entry must name a pair the vocabulary and the bundle both carry.
func requireNoDroppedEntry(t *testing.T, c cfg.Config) {
	t.Helper()
	if d := c.HostedAvoidableDropped(); len(d) != 0 {
		t.Fatalf("officer entries dropped: %+v", d)
	}
}

// gharalisWaterSpell is the spell of the config's 3345 Boiling Water mechanic.
func gharalisWaterSpell(t *testing.T, c cfg.Config) int64 {
	t.Helper()
	rule, _ := c.Encounter(3345)
	for _, m := range rule.Mechanics {
		if m.ID == gharalisWaterID {
			return m.Spell.ID
		}
	}
	t.Fatal("encounter 3345 has no Boiling Water mechanic")
	return 0
}
