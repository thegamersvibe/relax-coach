package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const seedDir = "../../../../rules/raid"

var dataFiles = []string{
	"scoring.json", "specs.json", "spec-ids.json", "support.json",
	"encounters-candidate.json", "encounters-enabled.json", "consumables.json",
	"realm-labels.json", "instances.json", "talent-nodes.json", "class-spells.json", "enchants.json", "prep-rules.json",
}

func TestSeedFiles(t *testing.T) {
	t.Parallel()
	for _, name := range dataFiles {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(seedDir, name))
			if err != nil {
				t.Fatal(err)
			}
			var file struct {
				Schema  int    `json:"schema"`
				Version string `json:"version"`
				Source  string `json:"source"`
			}
			if err := json.Unmarshal(b, &file); err != nil {
				t.Fatal(err)
			}
			schema := 1
			if name == "scoring.json" {
				schema = 2
			}
			if file.Schema != schema || file.Version == "" || file.Source == "" {
				t.Fatalf("missing version/provenance: %+v", file)
			}
		})
	}
}

// Seeded boss-unit override (architect, from both real Stratholme logs): Balnazzar's boss unit is NPC 10812
// on every line; 10813 is a guard from Classic data. The other Stratholme encounters need none.
func TestSeedBalnazzarBossUnits(t *testing.T) {
	t.Parallel()
	c, err := cfg.Load(seedDir)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := c.Encounter(478)
	if !ok || e.Name != "Balnazzar" || len(e.BossUnits) != 2 || e.BossUnits[0].ID != 10812 || e.BossUnits[1].ID != 10813 {
		t.Fatalf("encounter 478: %+v %v", e, ok)
	}
	// A localized client logs other names: the selectors carry no name, so
	// the NPC id alone picks the boss unit (the English label is in source).
	for i, u := range e.BossUnits {
		if u.Name != "" {
			t.Errorf("encounter 478 boss unit %d carries a name: %+v", i, u)
		}
	}
	if got := c.OutputTargets(478); got.Mode != "boss_only" {
		t.Errorf("output stays boss-only: %+v", got)
	}
	if _, ok := c.Encounter(479); ok {
		t.Error("no other encounter is seeded")
	}
}

// Seeded Hyjal Summit rules (one real log, 10-11 Dec): Gharalis 3345 lists its
// Vehicle- boss (250075) and Kathris (254472) by NPC id, with no name (a
// localized client logs other names); three mechanics are avoidable,
// Wild Slash for non-tanks only, the other two for every role. Nothing else
// on 3337 or 3345 is entered, and Old Gloomlurker 3338 has no entry.
func TestSeedHyjalRules(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	type mech struct {
		id    string
		spell int64
		roles string
	}
	for _, want := range []struct {
		id    int64
		units []int64
		mechs []mech
	}{
		{3337, nil, []mech{{"hyjal-bandalar-wild-slash", 1250494, "dps,healer"}}},
		{3345, []int64{250075, 254472}, []mech{{"hyjal-gharalis-rotting-spit-pool", 1263738, ""}, {"hyjal-gharalis-boiling-water", 1328846, ""}}},
	} {
		e, ok := c.Encounter(want.id)
		if !ok || len(e.BossUnits) != len(want.units) || len(e.Mechanics) != len(want.mechs) {
			t.Fatalf("encounter %d: %+v %v", want.id, e, ok)
		}
		for i, u := range want.units {
			if e.BossUnits[i].ID != u || e.BossUnits[i].Name != "" {
				t.Errorf("encounter %d boss unit %d: %+v, want id %d and no name", want.id, i, e.BossUnits[i], u)
			}
		}
		for i, m := range want.mechs {
			got := e.Mechanics[i]
			if got.ID != m.id || got.Spell.ID != m.spell || !got.Avoidable || strings.Join(got.Roles, ",") != m.roles || got.Spell.Source == nil || got.Spell.Source.Kind != "forever_source" || got.EvidenceSource.Kind != "real_log" {
				t.Errorf("encounter %d mechanic %d: %+v", want.id, i, got)
			}
		}
	}
	if _, ok := c.Encounter(3338); ok {
		t.Error("Old Gloomlurker 3338 has no confirmed avoidable mechanic and no entry")
	}
}

// Seeded raid instances, each seen in a real log: Hyjal Summit (2981,
// difficulty 242, 20-player boss encounters) and The Barrow Deeps (3052,
// difficulty 243, up to seven group members in one pull, above
// raid_group_size_above). Listed raids are raids at any group size.
func TestSeedRaidInstances(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	for _, want := range []cfg.Instance{
		{ID: 329, Name: "Stratholme", Kind: "dungeon"},
		{ID: 2981, Name: "Hyjal Summit", Kind: "raid"},
		{ID: 3052, Name: "The Barrow Deeps", Kind: "raid"},
	} {
		found := false
		for _, i := range c.Instances.Instances {
			if i.ID == want.ID {
				found = i.Name == want.Name && i.Kind == want.Kind && i.Source != ""
			}
		}
		if !found {
			t.Fatalf("instance %d %q %s not seeded with a source", want.ID, want.Name, want.Kind)
		}
		if want.Kind != "raid" {
			continue
		}
		for _, group := range []int64{0, 5, 20} {
			if kind, listed := c.InstanceKind(want.ID, group); kind != model.RunRaid || !listed {
				t.Fatalf("instance %d group %d: kind=%v listed=%v", want.ID, group, kind, listed)
			}
		}
	}
	if len(c.Instances.Instances) != 3 {
		t.Fatalf("instances=%d", len(c.Instances.Instances))
	}
}
