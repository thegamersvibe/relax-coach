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

// Validation cases edit the first records, not the seed's catalogue sizes.
// Keep all three Warrior profiles and their matching ids/support, plus two
// candidates for duplicate tests. Full seed, reload and ownership tests still
// use the complete directory; every validation assertion remains unchanged.
// Only immutable fixture BYTES are shared. Every case writes its own directory
// and calls the real Load; neither decoded Configs nor loader results are cached.
var validationSample = sync.OnceValues(func() (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, name := range dataFiles {
		b, err := os.ReadFile(filepath.Join(seedDir, name))
		if err != nil {
			return nil, err
		}
		switch name {
		case "specs.json", "spec-ids.json", "support.json", "encounters-candidate.json", "talent-nodes.json",
			"encounters-enabled.json", "enchants.json", "prep-rules.json":
			var d map[string]any
			if err := json.Unmarshal(b, &d); err != nil {
				return nil, err
			}
			switch name {
			case "talent-nodes.json":
				d["trees"] = map[string]any{"1117": d["trees"].(map[string]any)["1117"]}
			case "specs.json":
				d["profiles"] = d["profiles"].([]any)[:3]
				var capable []any // keep only ids of the retained warrior profiles
				for _, id := range d["tank_capable"].([]any) {
					if strings.HasPrefix(id.(string), "WARRIOR.") {
						capable = append(capable, id)
					}
				}
				d["tank_capable"] = capable
			case "spec-ids.json":
				d["classes"] = map[string]any{"WARRIOR": d["classes"].(map[string]any)["WARRIOR"]}
			case "support.json":
				d["effects"] = d["effects"].([]any)[:4]
			case "encounters-candidate.json":
				d["encounters"] = d["encounters"].([]any)[:2]
			default:
				trimLongLists(name, d)
			}
			b, err = json.Marshal(d)
			if err != nil {
				return nil, err
			}
		}
		files[name] = b
	}
	return files, nil
})

// trimLongLists cuts the three long lists no refusal case reads past the
// start: two boss rules, three enchant names and one item of each category.
func trimLongLists(name string, d map[string]any) {
	switch name {
	case "encounters-enabled.json":
		d["encounters"] = d["encounters"].([]any)[:2]
	case "enchants.json":
		d["known_enchants"] = d["known_enchants"].([]any)[:3]
	case "prep-rules.json":
		var items []any
		seen := map[any]bool{}
		for _, v := range d["catalogue"].([]any) {
			if category := v.(map[string]any)["category"]; !seen[category] {
				seen[category] = true
				items = append(items, v)
			}
		}
		d["catalogue"] = items
	}
}

// requireTrimmedLists checks that small holds full's records of the three
// trimmed lists unchanged, then gives full the same lists for a whole compare.
func requireTrimmedLists(t *testing.T, full, small *cfg.Config) {
	t.Helper()
	if len(small.Encounters.Encounters) != 2 || !reflect.DeepEqual(full.Encounters.Encounters[:2], small.Encounters.Encounters) {
		t.Fatal("the trimmed boss rules are not the first two shipped ones")
	}
	if len(small.Enchants.KnownEnchants) != 3 || !reflect.DeepEqual(full.Enchants.KnownEnchants[:3], small.Enchants.KnownEnchants) {
		t.Fatal("the trimmed enchants are not the first three shipped ones")
	}
	var items []cfg.PrepItem
	seen := map[string]bool{}
	for _, it := range full.PrepRules.Catalogue {
		if !seen[it.Category] {
			seen[it.Category] = true
			items = append(items, it)
		}
	}
	if len(items) < 2 || !reflect.DeepEqual(items, small.PrepRules.Catalogue) {
		t.Fatal("the trimmed catalogue is not the first shipped item of each category")
	}
	full.Encounters.Encounters = small.Encounters.Encounters
	full.Enchants.KnownEnchants = small.Enchants.KnownEnchants
	full.PrepRules.Catalogue = small.PrepRules.Catalogue
}

func copyValidationData(t *testing.T) string {
	t.Helper()
	files, err := validationSample()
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

func TestRound2ValidationSample(t *testing.T) {
	t.Parallel()
	full := load(t, seedDir)
	small := load(t, copyValidationData(t))
	if len(small.Specs.Profiles) != 3 || len(small.SpecIDs.Classes) != 1 || len(small.Support.Effects) != 4 || len(small.Candidates.Encounters) != 2 {
		t.Fatalf("validation fixture still repeats the full catalogues: profiles=%d classes=%d effects=%d candidates=%d",
			len(small.Specs.Profiles), len(small.SpecIDs.Classes), len(small.Support.Effects), len(small.Candidates.Encounters))
	}
	if len(small.TalentNodes.Trees) != 1 || !reflect.DeepEqual(full.TalentNodes.Trees["1117"], small.TalentNodes.Trees["1117"]) ||
		!reflect.DeepEqual(full.TalentNodes.MaxRanks, small.TalentNodes.MaxRanks) ||
		!reflect.DeepEqual(full.Specs.Profiles[:3], small.Specs.Profiles) ||
		!reflect.DeepEqual(full.SpecIDs.Classes["WARRIOR"], small.SpecIDs.Classes["WARRIOR"]) ||
		!reflect.DeepEqual(full.Support.Effects[:4], small.Support.Effects) ||
		!reflect.DeepEqual(full.Candidates.Encounters[:2], small.Candidates.Encounters) {
		t.Fatal("sampling changed a retained record")
	}
	requireTrimmedLists(t, full, small)
	if !reflect.DeepEqual(full.Enchants, small.Enchants) || !reflect.DeepEqual(full.PrepRules, small.PrepRules) ||
		!reflect.DeepEqual(full.Healers, small.Healers) || !reflect.DeepEqual(full.ClassSpells, small.ClassSpells) {
		t.Fatal("sampling changed the rest of a trimmed or an unrelated file")
	}
	if !reflect.DeepEqual(full.Scoring, small.Scoring) || !reflect.DeepEqual(full.Encounters, small.Encounters) ||
		!reflect.DeepEqual(full.Consumables, small.Consumables) || !reflect.DeepEqual(full.Realms, small.Realms) ||
		!reflect.DeepEqual(full.Instances, small.Instances) {
		t.Fatal("sampling changed an unrelated catalogue")
	}
}
