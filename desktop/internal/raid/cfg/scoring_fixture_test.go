package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Scoring and schema boundary cases still exercise the real nine-file Load path, without
// repeatedly decoding every unrelated profile/support row under the race tool.
// Cache only immutable bytes; each case gets its own writable directory.
var scoringFixture = sync.OnceValues(func() (map[string][]byte, error) {
	full, err := cfg.Load(seedDir)
	if err != nil {
		return nil, err
	}
	c := full.Snapshot()
	class := c.Specs.Profiles[0].ClassName
	profiles := []cfg.Profile{}
	needed := map[string]bool{}
	for _, p := range c.Specs.Profiles {
		if p.ClassName != class {
			continue
		}
		profiles = append(profiles, p)
		for _, id := range p.Support {
			needed[id] = true
		}
	}
	c.Specs.Profiles = profiles
	capable := []string{}
	for _, id := range c.Specs.TankCapable {
		if strings.HasPrefix(id, class+".") {
			capable = append(capable, id)
		}
	}
	c.Specs.TankCapable = capable
	c.SpecIDs.Classes = map[string][]cfg.SpecID{class: c.SpecIDs.Classes[class]}
	effects := []cfg.SupportEffect{}
	for _, e := range c.Support.Effects {
		if needed[e.ID] {
			effects = append(effects, e)
		}
	}
	c.Support.Effects = effects
	trees, ranks := map[string]cfg.TalentTree{}, map[int64]int64{}
	for id, tree := range c.TalentNodes.Trees {
		if tree.Class != class {
			continue
		}
		trees[id] = tree
		for _, tab := range tree.Tabs {
			for _, node := range tab.Nodes {
				ranks[node] = c.TalentNodes.MaxRanks[node]
			}
		}
	}
	c.TalentNodes.Trees, c.TalentNodes.MaxRanks = trees, ranks
	docs := map[string]any{
		"scoring.json": c.Scoring, "specs.json": c.Specs, "spec-ids.json": c.SpecIDs,
		"support.json": c.Support, "healer-support.json": c.Healers, "encounters-candidate.json": c.Candidates,
		"encounters-enabled.json": c.Encounters, "consumables.json": c.Consumables,
		"realm-labels.json": c.Realms, "instances.json": c.Instances, "talent-nodes.json": c.TalentNodes, "class-spells.json": c.ClassSpells,
		"enchants.json": c.Enchants, "prep-rules.json": c.PrepRules,
	}
	files := map[string][]byte{}
	for name, doc := range docs {
		b, err := json.Marshal(doc)
		if err != nil {
			return nil, err
		}
		switch name {
		case "encounters-enabled.json", "enchants.json", "prep-rules.json":
			var d map[string]any
			if err := json.Unmarshal(b, &d); err != nil {
				return nil, err
			}
			trimLongLists(name, d)
			if b, err = json.Marshal(d); err != nil {
				return nil, err
			}
		}
		files[name] = b
	}
	return files, nil
})

func copyScoringData(t *testing.T) string {
	t.Helper()
	files, err := scoringFixture()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range dataFiles {
		if err := os.WriteFile(filepath.Join(dir, name), files[name], 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestScoringFixture(t *testing.T) {
	t.Parallel()
	full := load(t, seedDir).Snapshot()
	dir := copyScoringData(t)
	small := load(t, dir).Snapshot()
	class := full.Specs.Profiles[0].ClassName
	wantProfiles := []cfg.Profile{}
	needed := map[string]bool{}
	for _, p := range full.Specs.Profiles {
		if p.ClassName != class {
			continue
		}
		wantProfiles = append(wantProfiles, p)
		for _, id := range p.Support {
			needed[id] = true
		}
	}
	if len(small.Specs.Profiles) != 3 || !reflect.DeepEqual(small.Specs.Profiles, wantProfiles) {
		t.Fatal("compact fixture changed the retained class profiles")
	}
	if len(small.SpecIDs.Classes) != 1 || !reflect.DeepEqual(small.SpecIDs.Classes[class], full.SpecIDs.Classes[class]) {
		t.Fatal("compact fixture changed the retained class spec ids")
	}
	if len(small.TalentNodes.Trees) != 1 {
		t.Fatal("compact fixture lost the three-tab tree")
	}
	for id, tree := range small.TalentNodes.Trees {
		if !reflect.DeepEqual(tree, full.TalentNodes.Trees[id]) {
			t.Fatal("compact fixture changed its tree")
		}
		for _, tab := range tree.Tabs {
			for _, node := range tab.Nodes {
				if small.TalentNodes.MaxRanks[node] != full.TalentNodes.MaxRanks[node] {
					t.Fatal("compact fixture changed a rank cap")
				}
			}
		}
	}
	wantEffects := []cfg.SupportEffect{}
	for _, e := range full.Support.Effects {
		if needed[e.ID] {
			wantEffects = append(wantEffects, e)
		}
	}
	if !reflect.DeepEqual(small.Support.Effects, wantEffects) {
		t.Fatal("compact fixture changed support references")
	}
	// After accounting for only the trimmed identity/support collections, all other
	// metadata, scoring values and catalogue contents must be identical.
	wantCapable := []string{}
	for _, id := range full.Specs.TankCapable {
		if strings.HasPrefix(id, class+".") {
			wantCapable = append(wantCapable, id)
		}
	}
	if len(wantCapable) == 0 || !reflect.DeepEqual(small.Specs.TankCapable, wantCapable) {
		t.Fatal("compact fixture changed the retained tank_capable ids")
	}
	full.Specs.Profiles = small.Specs.Profiles
	full.Specs.TankCapable = small.Specs.TankCapable
	full.SpecIDs.Classes = small.SpecIDs.Classes
	full.Support.Effects = small.Support.Effects
	full.TalentNodes = small.TalentNodes
	requireTrimmedLists(t, &full, &small)
	if !reflect.DeepEqual(full, small) {
		t.Fatal("compact fixture changed unrelated configuration")
	}
	change(t, dir, "scoring.json", func(d map[string]any) { d["gcd_ms"] = 7 })
	if got := load(t, copyScoringData(t)); *got.Scoring.GCDMs != *full.Scoring.GCDMs {
		t.Fatal("a test edit contaminated cached fixture bytes")
	}
}
