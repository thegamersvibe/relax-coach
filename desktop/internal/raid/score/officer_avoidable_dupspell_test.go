package score_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// spitStayFight is the fight of مانع's proxy198h dupspell probe: three
// Rotting Spit hits on the tank, two of them a stay. The role-wide mechanic
// (stay within 2 s) admits one, the tank-only twin all three.
func spitStayFight() model.Fight {
	boss := mt.Creature("Gharalis the Abyssal", 250075)
	start, end := mt.Encounter(model.Encounter{ID: 3345, GroupSize: 10, InstanceID: model.Some(2981), Success: model.Some(1), FightMs: model.Some(60000)}, 100000, 160000)
	b := mt.NewFight("pull-1", *end.Enc, start, end).BossUnits(boss)
	tk, d := mt.Player("Alia-Stone-PvP-EU"), mt.Player("Bram-Oak-Hill-PvP-EU")
	b.Players(tk).Role(tk, "tank").Players(d).Role(d, "dps")
	f := b.Build()
	f.InstanceID, f.EncounterID = 2981, 3345
	for _, p := range f.Players {
		f.Events = append(f.Events, mt.At(101500).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{TimeMs: 101500, Kind: model.CastSuccess, Src: p})
		hp := mt.At(101000).Src(p).Dst(p).Heal(1, 0).Build()
		hp.InfoUnit, hp.HPMax = p.ID, model.Some(100000)
		f.Events = append(f.Events, hp)
	}
	for _, ms := range []int64{105000, 106000, 125000} {
		f.Events = append(f.Events, mt.At(ms).Src(boss).Dst(tk).Spell(1263738, "Rotting Spit").Damage(5000, 0).Build())
	}
	return f
}

// Two mechanics on one spell admitting different hits: the classification
// count is the union, equal to the built-in per-spell count (3 hits, 15000),
// not the last mechanic's set (1 hit) and not one count per mechanic (4).
func TestOfficerAvoidableDuplicateSpellCountsTheUnion(t *testing.T) {
	f := spitStayFight()
	tk := f.Players[0]
	builtIn := avoidableCounts(t, f, twinMechanicConfig(t, "", true), tk).Evidence.Counts
	if builtIn["avoidable_spell_1263738_hits"] != 3 || builtIn["avoidable_spell_1263738_damage"] != 15000 {
		t.Fatalf("control: built-in admits the 3 tank hits: %+v", builtIn)
	}
	for _, section := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":true,"weight":0.5}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
	} {
		got := avoidableCounts(t, f, twinMechanicConfig(t, section, true), tk).Evidence.Counts
		if got["officer_avoidable_hits.1263738"] != 3 || got["officer_avoidable_damage.1263738"] != 15000 {
			t.Errorf("%s: classification %d hits / %d damage, built-in 3 / 15000", section,
				got["officer_avoidable_hits.1263738"], got["officer_avoidable_damage.1263738"])
		}
	}
}

// twinMechanicRules is the shipped rule set with one 3345 mechanic listed
// twice under different mechanic ids. Plain (tankFirst false): Boiling Water
// (1328846) twinned at the end, both admitting every hit. tankFirst: Rotting
// Spit (1263738) gets a tank-only twin without reaction_ms in front, so the
// role-wide mechanic, read last, admits a subset of the tank twin's hits (the
// rule edit of مانع's proxy198h probe).
func twinMechanicRules(t *testing.T, tankFirst bool) fs.FS {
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
		spell := 1328846.0
		if tankFirst {
			spell = 1263738
		}
		for _, m := range mechs {
			mech := m.(map[string]any)
			if mech["spell"].(map[string]any)["id"].(float64) != spell {
				continue
			}
			twin := map[string]any{}
			for k, v := range mech {
				twin[k] = v
			}
			twin["id"] = mech["id"].(string) + "-twin"
			if tankFirst {
				twin["roles"] = []any{"tank"}
				delete(twin, "reaction_ms")
				delete(twin, "min_reaction_ms")
				enc["mechanics"] = append([]any{twin}, mechs...)
			} else {
				enc["mechanics"] = append(mechs, twin)
			}
			twinned = true
			break
		}
	}
	if !twinned {
		t.Fatal("no mechanic to twin in encounter 3345")
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files["encounters-enabled.json"] = &fstest.MapFile{Data: b}
	return files
}

func twinMechanicConfig(t *testing.T, section string, tankFirst bool) cfg.Config {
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
	c, err := cfg.LoadHostedFS(twinMechanicRules(t, tankFirst), raw)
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
	builtIn := avoidableCounts(t, f, twinMechanicConfig(t, "", false), a).Evidence.Counts
	if builtIn["avoidable_spell_1328846_hits"] != 1 || builtIn["avoidable_spell_1328846_damage"] != 30000 {
		t.Fatalf("control: built-in counts the hit once: %+v", builtIn)
	}
	for _, section := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`,
		`{"enabled":false,"abilities":[],"progressBosses":[]}`,
	} {
		got := avoidableCounts(t, f, twinMechanicConfig(t, section, false), a).Evidence.Counts
		if got["officer_avoidable_hits.1328846"] != builtIn["avoidable_spell_1328846_hits"] ||
			got["officer_avoidable_damage.1328846"] != builtIn["avoidable_spell_1328846_damage"] {
			t.Errorf("%s: classification %d hits / %d damage, built-in %d / %d", section,
				got["officer_avoidable_hits.1328846"], got["officer_avoidable_damage.1328846"],
				builtIn["avoidable_spell_1328846_hits"], builtIn["avoidable_spell_1328846_damage"])
		}
	}
}

// buiden review (non-blocking): the officer lines are per ability, not per
// mechanic. Two mechanics on Boiling Water give one line.
func TestOfficerAvoidableExplanationsOnceAnAbility(t *testing.T) {
	f := officerWaterFight()
	c := twinMechanicConfig(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`, false)
	got := avoidableCounts(t, f, c, f.Players[0]).Evidence.Counts
	lines := score.OfficerAvoidableExplanations(3345, got, c)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "Boiling Water: weight 0.5 set by officers; 30000 damage weighted.") {
		t.Fatalf("officer lines %q, want one Boiling Water line", lines)
	}
}
