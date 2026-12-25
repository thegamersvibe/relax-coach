package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The snapshot tests (Forever, melee cells, eras) edit a baseline file, not
// the rules around it. They load the shipped rules cut to the classes their
// snapshots name, through the real loader. Only the fixture bytes are shared;
// every case gets its own copy. Tests that compare with the shipped config
// use shippedForeverFiles or mapConfig.
var baselineClasses = []string{"WARRIOR", "PRIEST", "DRUID"}

var baselineSample = sync.OnceValues(func() (map[string][]byte, error) {
	keep := func(class any) bool { return slices.Contains(baselineClasses, class.(string)) }
	docs := map[string]map[string]any{}
	files := map[string][]byte{}
	for _, name := range dataFiles {
		b, err := os.ReadFile(filepath.Join(seedDir, name))
		if err != nil {
			return nil, err
		}
		files[name] = b
		var d map[string]any
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, err
		}
		docs[name] = d
	}
	filter := func(name, key string, keep func(any) bool) {
		docs[name][key] = slices.DeleteFunc(docs[name][key].([]any), func(v any) bool { return !keep(v) })
	}
	needed := map[any]bool{}
	filter("specs.json", "profiles", func(v any) bool {
		p := v.(map[string]any)
		if !keep(p["class_name"]) {
			return false
		}
		for _, id := range p["support"].([]any) {
			needed[id] = true
		}
		return true
	})
	filter("specs.json", "tank_capable", func(v any) bool {
		class, _, _ := strings.Cut(v.(string), ".")
		return keep(class)
	})
	filter("support.json", "effects", func(v any) bool { return needed[v.(map[string]any)["id"]] })
	classes := docs["spec-ids.json"]["classes"].(map[string]any)
	for class := range classes {
		if !keep(class) {
			delete(classes, class)
		}
	}
	trees := docs["talent-nodes.json"]["trees"].(map[string]any)
	for id, tree := range trees {
		if !keep(tree.(map[string]any)["class"]) {
			delete(trees, id)
		}
	}
	candidates := docs["encounters-candidate.json"]
	candidates["encounters"] = candidates["encounters"].([]any)[:2]
	for _, name := range []string{"specs.json", "support.json", "spec-ids.json", "talent-nodes.json",
		"encounters-candidate.json", "encounters-enabled.json", "enchants.json", "prep-rules.json"} {
		trimLongLists(name, docs[name])
		b, err := json.Marshal(docs[name])
		if err != nil {
			return nil, err
		}
		files[name] = b
	}
	return files, nil
})

// sampleConfig is mapConfig for the snapshot tests.
func sampleConfig(t *testing.T) fstest.MapFS {
	t.Helper()
	sample, err := baselineSample()
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for name, b := range sample {
		files[name] = &fstest.MapFile{Data: slices.Clone(b)}
	}
	return files
}

// Every record the sample keeps is the shipped one, and nothing outside the
// cut lists changes.
func TestBaselineSample(t *testing.T) {
	t.Parallel()
	loaded, err := cfg.LoadFS(sampleConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	full, small := load(t, seedDir).Snapshot(), loaded.Snapshot()
	keep := func(class string) bool { return slices.Contains(baselineClasses, class) }
	needed := map[string]bool{}
	full.Specs.Profiles = slices.DeleteFunc(full.Specs.Profiles, func(p cfg.Profile) bool {
		if !keep(p.ClassName) {
			return true
		}
		for _, id := range p.Support {
			needed[id] = true
		}
		return false
	})
	full.Specs.TankCapable = slices.DeleteFunc(full.Specs.TankCapable, func(id string) bool {
		class, _, _ := strings.Cut(id, ".")
		return !keep(class)
	})
	full.Support.Effects = slices.DeleteFunc(full.Support.Effects, func(e cfg.SupportEffect) bool { return !needed[e.ID] })
	for class := range full.SpecIDs.Classes {
		if !keep(class) {
			delete(full.SpecIDs.Classes, class)
		}
	}
	for id, tree := range full.TalentNodes.Trees {
		if !keep(tree.Class) {
			delete(full.TalentNodes.Trees, id)
		}
	}
	full.Candidates.Encounters = full.Candidates.Encounters[:2]
	if len(small.SpecIDs.Classes) != len(baselineClasses) || len(small.TalentNodes.Trees) != len(baselineClasses) || len(small.Specs.TankCapable) == 0 {
		t.Fatalf("sample classes=%d trees=%d tank_capable=%v", len(small.SpecIDs.Classes), len(small.TalentNodes.Trees), small.Specs.TankCapable)
	}
	requireTrimmedLists(t, &full, &small)
	if !reflect.DeepEqual(full, small) {
		t.Fatal("the sample changed a retained or an unrelated record")
	}
	files := sampleConfig(t)
	files["scoring.json"].Data[0] = 'x'
	if sampleConfig(t)["scoring.json"].Data[0] == 'x' {
		t.Fatal("a test edit reached the shared fixture bytes")
	}
}
