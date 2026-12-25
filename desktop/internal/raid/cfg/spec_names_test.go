package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Owner ruling: specs are the talent-tree names only. Shockadin, Enhancement
// tank and the three Battle Mage builds are gearing styles, not specs, so they
// have no spec id, profile or card.
var gearingStyles = []string{"PALADIN.shockadin", "SHAMAN.enhancement_tank",
	"MAGE.battlemage_frost", "MAGE.battlemage_fire", "MAGE.battlemage_arcane"}

var gearingStyleText = regexp.MustCompile(`(?i)shockadin|battle.?mage|enhancement.?tank`)

func TestSpecIDsAreTalentTreeNames(t *testing.T) {
	c := load(t, seedDir)
	tabs := map[string]bool{}
	for _, tree := range c.TalentNodes.Trees {
		for _, tab := range tree.Tabs {
			tabs[tree.Class+"."+tab.Tab] = true
		}
	}
	ids, extra := 0, []string{}
	for class, list := range c.SpecIDs.Classes {
		for _, id := range list {
			ids++
			if !tabs[class+"."+id.ID] {
				extra = append(extra, class+"."+id.ID)
			}
		}
	}
	sort.Strings(extra)
	// DRUID.bear stays its own card beside DRUID.feral: same tree, another
	// role and other consumables.
	if ids != 28 || len(c.Specs.Profiles) != 28 || !reflect.DeepEqual(extra, []string{"DRUID.bear"}) {
		t.Fatalf("spec ids=%d profiles=%d not a talent tree=%v", ids, len(c.Specs.Profiles), extra)
	}
	for _, id := range gearingStyles {
		if _, ok := c.Profile(id); ok {
			t.Errorf("%s is a gearing style, not a spec", id)
		}
		if slices.Contains(c.TankCapableSpecs(), id) || slices.Contains(c.PrimaryTankSpecs(), id) {
			t.Errorf("%s still listed as a tank spec", id)
		}
	}
	for _, p := range c.Specs.Profiles {
		if gearingStyleText.MatchString(p.Comparison + " " + p.CalibrationNote + " " + p.Source) {
			t.Errorf("%s still refers to a gearing style", p.ID)
		}
	}
}

// No shipped rules file names a removed id or label; the embedded copy is
// byte-compared with these files by raidrules.TestRaidEmbeddedBytes.
func TestRulesNameNoGearingStyle(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(seedDir)
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		files++
		b, err := os.ReadFile(filepath.Join(seedDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if gearingStyleText.Match(b) {
			t.Errorf("%s names a gearing style: %q", e.Name(), gearingStyleText.Find(b))
		}
	}
	if files != 16 { // 16: healer-support.json (scoring 1.10.5)
		t.Fatalf("checked %d rules files, want 16", files)
	}
}

func editForever(t *testing.T, files fstest.MapFS, edit func(map[string]any)) {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(files["baseline-forever.json"].Data, &v); err != nil {
		t.Fatal(err)
	}
	edit(v)
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"].Data = b
}

// Every loader that already refuses an unknown spec id now refuses a removed
// one: a specs.json profile, tank_capable and a prep-rules spec card.
// dpsCards keys are form-checked only, so a removed id there still loads; it
// never applies, because no player resolves to it. A baseline cell's profile
// is the exception: it loads as an unmapped cell (see the end of the test).
func TestLoadersRefuseGearingStyleIDs(t *testing.T) {
	t.Parallel()
	for _, id := range gearingStyles {
		class, spec, _ := strings.Cut(id, ".")
		t.Run(id, func(t *testing.T) {
			dir := copyData(t)
			change(t, dir, "specs.json", func(d map[string]any) {
				profiles := d["profiles"].([]any)
				for _, p := range profiles {
					if m := p.(map[string]any); m["class_name"] == class {
						renamed := map[string]any{}
						for k, v := range m {
							renamed[k] = v
						}
						renamed["id"], renamed["spec"] = id, spec
						d["profiles"] = append(profiles, renamed)
						return
					}
				}
				t.Fatalf("no %s profile to copy", class)
			})
			refusedField(t, dir, "specs.json", "profiles")

			dir = copyData(t)
			change(t, dir, "specs.json", func(d map[string]any) { d["tank_capable"] = append(d["tank_capable"].([]any), id) })
			refusedField(t, dir, "specs.json", "tank_capable")

			doc := syntheticPrep()
			doc["specs"].(map[string]any)[id] = doc["specs"].(map[string]any)["WARRIOR.fury"]
			// The full profile list: the sample has no Shaman, Paladin or Mage,
			// so it would refuse these ids whatever the comparison does.
			refusedField(t, writePrepIn(t, copyData(t), doc), "prep-rules.json", "unknown spec")

			doc = syntheticPrep()
			doc["dpsCards"].(map[string]any)[id] = "melee"
			if _, ok := load(t, writePrepIn(t, copyData(t), doc)).Profile(id); ok {
				t.Fatal("a dpsCards key made a profile")
			}

			files := shippedForeverFiles(t)
			editForever(t, files, func(v map[string]any) {
				cell := v["cells"].([]any)[0].(map[string]any)
				cell["class"], cell["profile"] = class[:1]+strings.ToLower(class[1:]), id
			})
			// The one place a removed id is read without a refusal: a baseline
			// written while it was valid keeps loading, with that cell unmapped.
			got, err := cfg.LoadFS(files)
			if err != nil || got.Forever.Cells[0].Profile != nil {
				t.Fatalf("baseline cell naming %s: err=%v, want it loaded as an unmapped cell", id, err)
			}
			if _, _, ok := got.ForeverCell(3062, id, "dps"); ok {
				t.Fatalf("%s calibrates from the baseline", id)
			}
		})
	}
}
