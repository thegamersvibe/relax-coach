package pipeline

// Proxy probe (PR #198 delta 4d571bd), latent: two mechanics of one
// encounter on the same spell (validate.go does not forbid it; mechanic ids
// differ). The built-in scorer counts one admitted hit once over the union of
// both mechanics; officerAvoidableCounts assigns (=) per mechanic, so the
// classification count is the LAST mechanic's admitted set only.

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// dupSpellRules is the retired Gharalis entry with Rotting Spit on the listed
// pair {3345,1328846} (spitOnWater, so the officer entries below reach it),
// plus a tank-only copy of the Rotting Spit pool mechanic on the same spell.
func dupSpellRules(t *testing.T) fs.FS {
	t.Helper()
	enc := retiredGharalis(t, spitOnWater)
	mechs := enc["mechanics"].([]any)
	spit := mechs[0].(map[string]any)
	tank := map[string]any{}
	for k, v := range spit {
		tank[k] = v
	}
	tank["id"] = "hyjal-gharalis-rotting-spit-tank"
	tank["roles"] = []any{"tank"}
	delete(tank, "reaction_ms")
	delete(tank, "min_reaction_ms")
	enc["mechanics"] = append([]any{tank}, mechs...)
	return gharalisRules(t, enc)
}

func dupSpellConfig(t *testing.T, section string) cfg.Config {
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
	c, err := cfg.LoadHostedFS(dupSpellRules(t), raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

func dupSpellFight() model.Fight {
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
	// Three spit hits on the tank, two of them a stay: the role-wide
	// mechanic (stay within 2 s) admits one, the tank mechanic all three.
	// Rotting Spit is spell 1328846 in dupSpellRules (spitOnWater).
	for _, ms := range []int64{105000, 106000, 125000} {
		f.Events = append(f.Events, mt.At(ms).Src(boss).Dst(tk).Spell(listedWater, "Rotting Spit").Damage(5000, 0).Build())
	}
	// Lines in log (time) order, as a real log writes them: an earlier stamp
	// after a later one is a backward clock step (cfg.Monotonic), which leaves
	// the fight unmeasured (#197).
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	return f
}

func dupSpellAvoid(t *testing.T, section string) map[string]AvoidHits {
	t.Helper()
	c := dupSpellConfig(t, section)
	f := dupSpellFight()
	scores := score.Score([]model.Fight{f}, nil, nil, c)
	avoid, _ := AdmittedRaidAvoidable(scores, map[string]model.Fight{f.ID: f}, c)
	return avoid
}

func TestProxy198hDuplicateSpellMechanicSummaryMatchesBuiltIn(t *testing.T) {
	want := dupSpellAvoid(t, "")
	if want["Rotting Spit"].Hits != 3 {
		t.Fatalf("control: built-in admits the 3 tank hits, got %v", want)
	}
	// Rotting Spit is spell 1328846 here (spitOnWater).
	for _, s := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
	} {
		if got := dupSpellAvoid(t, s); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: raid summary avoidable %v, built-in %v", s, got, want)
		}
	}
}
