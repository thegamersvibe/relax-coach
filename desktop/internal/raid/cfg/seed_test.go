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
	"scoring.json", "specs.json", "spec-ids.json", "support.json", "healer-support.json",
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
// localized client logs other names); three mechanics are avoidable per
// spell, Wild Slash for non-tanks only, Boiling Water for every role.
// Reeking Miasma and Rotting Spit (3345) are off since 21 Dec, so no mechanic
// in the file is a carrier mechanic; Heaven's Wrath (3337) is off (its carrier
// cannot be proven from the log). Old Gloomlurker 3338 has no mechanic, only
// its threat reset (Mournful Blow, 3 s).
func TestSeedHyjalRules(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	type mech struct {
		id               string
		spell            int64
		roles            string
		reaction         int64 // 0: none
		exemptAura, exAt int64 // exemptAura 0: none
	}
	for _, want := range []struct {
		id       int64
		units    []int64
		mechs    []mech
		carriers int
	}{
		{3337, nil, []mech{{"hyjal-bandalar-wild-slash", 1250494, "dps,healer", 0, 0, 0}}, 0},
		{3345, []int64{250075, 254472}, []mech{{"hyjal-gharalis-boiling-water", 1328846, "", 0, 1298627, 1500}}, 0},
		// T3: Khalith 3489 keeps base's damage targets (no boss units: the
		// max-health rule picks the caster); its melee unit is a melee_units
		// entry (TestMeleeUnits3489).
		{3489, nil, nil, 0},
	} {
		e, ok := c.Encounter(want.id)
		if !ok || len(e.BossUnits) != len(want.units) || len(e.Mechanics) != len(want.mechs)+want.carriers {
			t.Fatalf("encounter %d: %+v %v", want.id, e, ok)
		}
		for i, u := range want.units {
			if e.BossUnits[i].ID != u || e.BossUnits[i].Name != "" {
				t.Errorf("encounter %d boss unit %d: %+v, want id %d and no name", want.id, i, e.BossUnits[i], u)
			}
		}
		for i, m := range want.mechs {
			got := e.Mechanics[i]
			reactionOK := (m.reaction == 0 && got.ReactionMs == nil) || (got.ReactionMs != nil && *got.ReactionMs == m.reaction)
			exemptOK := (m.exemptAura == 0 && got.ExemptAura == 0 && got.ExemptAfterMs == nil) || (got.ExemptAura == m.exemptAura && got.ExemptAfterMs != nil && *got.ExemptAfterMs == m.exAt)
			if !reactionOK || !exemptOK {
				t.Errorf("encounter %d mechanic %d admission: %+v", want.id, i, got)
			}
			if got.ID != m.id || got.Spell.ID != m.spell || !got.Avoidable || got.Charge != "" || strings.Join(got.Roles, ",") != m.roles || got.Spell.Source == nil || got.Spell.Source.Kind != "forever_source" || got.EvidenceSource.Kind != "real_log" {
				t.Errorf("encounter %d mechanic %d: %+v", want.id, i, got)
			}
		}
		if len(e.ThreatResetSpellIDs) != 0 || e.ThreatResetMs != nil {
			t.Errorf("encounter %d has a threat reset: %+v", want.id, e)
		}
	}
	// No mechanic in the file is a carrier mechanic any more: the carrier
	// code paths stay but have nothing to charge.
	raw, err := os.ReadFile(filepath.Join(seedDir, "encounters-enabled.json"))
	if err != nil {
		t.Fatal(err)
	}
	var enabled cfg.Encounters
	if err := json.Unmarshal(raw, &enabled); err != nil {
		t.Fatal(err)
	}
	for _, enc := range enabled.Encounters {
		for _, m := range enc.Mechanics {
			if m.Charge != "" || m.CarrierAura != 0 || len(m.CarrierSpellIDs) != 0 {
				t.Errorf("encounter %d mechanic %s is a carrier mechanic: %+v", enc.ID, m.ID, m)
			}
		}
	}
	// Movement locks: Boiling Water is not charged during Piercing Wail
	// (1287735) or 1.5 s after it, and has no minimum reaction.
	g, _ := c.Encounter(3345)
	for _, m := range g.Mechanics {
		if len(m.LockAuras) != 1 || m.LockAuras[0] != 1287735 || m.LockAfterMs == nil || *m.LockAfterMs != 1500 {
			t.Errorf("Gharalis %s locks: %+v", m.ID, m)
		}
		if m.MinReactionMs != nil {
			t.Errorf("Gharalis %s min_reaction_ms: %+v", m.ID, m)
		}
	}
	// Sylvestris Rain of Arrows (21 Dec): healers only, a repeat counts from
	// 1.75 s to 2.3 s after the earlier tick, never during Storm Leap
	// (1272962) or 1.5 s after it.
	s, _ := c.Encounter(3340)
	if len(s.Mechanics) != 1 {
		t.Fatalf("Sylvestris 3340: %+v", s)
	}
	if r := s.Mechanics[0]; r.ID != "hyjal-sylvestris-rain-of-arrows" || r.Spell.ID != 1272606 || !r.Avoidable || strings.Join(r.Roles, ",") != "healer" ||
		r.ReactionMs == nil || *r.ReactionMs != 2300 || r.MinReactionMs == nil || *r.MinReactionMs != 1750 ||
		len(r.LockAuras) != 1 || r.LockAuras[0] != 1272962 || r.LockAfterMs == nil || *r.LockAfterMs != 1500 {
		t.Errorf("Sylvestris Rain of Arrows: %+v", r)
	}
	e, ok := c.Encounter(3338)
	if !ok || len(e.Mechanics) != 0 || len(e.BossUnits) != 0 || len(e.ThreatResetSpellIDs) != 1 || e.ThreatResetSpellIDs[0] != 1306438 || e.ThreatResetMs == nil || *e.ThreatResetMs != 3000 {
		t.Errorf("Old Gloomlurker 3338: %+v %v", e, ok)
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
