package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	if got := c.OutputTargets(478); got.Mode != "boss_only" {
		t.Errorf("output stays boss-only: %+v", got)
	}
	if _, ok := c.Encounter(479); ok {
		t.Error("no other encounter is seeded")
	}
}

// Seeded raid instances, each seen in a real log: Hyjal Summit (2981,
// difficulty 242, 20-player boss encounters) and The Barrow Deeps (3052,
// difficulty 243, up to seven group members in one pull, above
// raid_group_size_above). Listed raids are raids above raid_group_size_above
// and at group 0 (no size evidence); a smaller group reads as unlisted.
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
		for _, group := range []int64{0, 6, 20} {
			if kind, listed := c.InstanceKind(want.ID, group); kind != model.RunRaid || !listed {
				t.Fatalf("instance %d group %d: kind=%v listed=%v", want.ID, group, kind, listed)
			}
		}
		// A group of five or fewer reads as the unlisted map would.
		if kind, listed := c.InstanceKind(want.ID, 5); kind != model.RunUnknown || listed {
			t.Fatalf("instance %d group 5: kind=%v listed=%v", want.ID, kind, listed)
		}
	}
	if len(c.Instances.Instances) != 41 {
		t.Fatalf("instances=%d", len(c.Instances.Instances))
	}
}
