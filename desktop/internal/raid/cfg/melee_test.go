package cfg_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// W3 melee cells (D1 = b, 16 Dec): a separate optional file,
// baseline-melee.json, with its own loader and validator. Older apps never
// read it: their loader reads baseline-forever.json only, whose schema is
// unchanged. A bad file fails closed (ErrMeleeBaseline); absence is benign.

func meleeFixture(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "baseline-melee-synthetic.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func meleeFiles(t *testing.T, rules map[string]map[string]any, melee []byte) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	for name, v := range rules {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	if melee != nil {
		files["baseline-melee.json"] = &fstest.MapFile{Data: melee}
	}
	return files
}

func TestMelee_Admitted(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(meleeFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadFS(meleeFiles(t, w3Rules(t), raw))
	if err != nil {
		t.Fatal(err)
	}
	if c.Melee == nil || c.Melee.Version != "2026-12-20.1" || len(c.Melee.Cells) != 5 {
		t.Fatalf("melee = %+v", c.Melee)
	}
	for _, tc := range []struct {
		enc             int64
		profile, metric string
		want            float64
		ok              bool
	}{
		{3486, "WARRIOR.protection", "avoided", 0.3, true},
		{3486, "WARRIOR.protection", "crit_crush", 0.08, true},
		{3486, "DRUID.bear", "avoided", 0, false},         // 14 kills: under min_cell_kills 15
		{3486, "DRUID.bear", "crit_crush", 0.2, true},     // 15 kills: at the minimum
		{3483, "WARRIOR.protection", "avoided", 0, false}, // zero median cannot calibrate
		{3486, "PALADIN.protection", "avoided", 0, false}, // no cell
		{3491, "WARRIOR.protection", "avoided", 0, false},
		{3486, "WARRIOR.protection", "dps", 0, false},
		{3486, "", "avoided", 0, false},
	} {
		got, ok := c.MeleeCell(tc.enc, tc.profile, tc.metric)
		if ok != tc.ok || got != tc.want {
			t.Errorf("MeleeCell(%d, %q, %q) = %v, %v; want %v, %v", tc.enc, tc.profile, tc.metric, got, ok, tc.want, tc.ok)
		}
	}
	// A snapshot copy is detached.
	s := c.Snapshot()
	s.Melee.Cells[0].Median = 0.9
	if got, _ := c.MeleeCell(3486, "WARRIOR.protection", "avoided"); got != 0.3 {
		t.Fatalf("snapshot edit reached the config: %v", got)
	}
}

func TestMelee_AbsentIsBenign(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadFS(meleeFiles(t, w3Rules(t), nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Melee != nil {
		t.Fatal("melee loaded without a file")
	}
	if _, ok := c.MeleeCell(3486, "WARRIOR.protection", "avoided"); ok {
		t.Fatal("a cell without a file")
	}
}

func TestMelee_MinCellKillsFromRule(t *testing.T) {
	t.Parallel()
	raw, _ := json.Marshal(meleeFixture(t))
	rules := w3Rules(t)
	rules["scoring.json"]["tank_survival"].(map[string]any)["min_cell_kills"] = 14.0
	c, err := cfg.LoadFS(meleeFiles(t, rules, raw))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := c.MeleeCell(3486, "DRUID.bear", "avoided"); !ok || got != 0.25 {
		t.Fatalf("min_cell_kills 14: bear avoided = %v, %v", got, ok)
	}
}

func TestMelee_Refusals(t *testing.T) {
	t.Parallel()
	cell := func(v map[string]any) map[string]any { return v["cells"].([]any)[0].(map[string]any) }
	for name, edit := range map[string]func(map[string]any){
		"unknown root":       func(v map[string]any) { v["extra"] = 1 },
		"unknown source key": func(v map[string]any) { v["source"].(map[string]any)["extra"] = 1 },
		"unknown cell key":   func(v map[string]any) { cell(v)["p75"] = 0.4 },
		"missing cells":      func(v map[string]any) { delete(v, "cells") },
		"missing kills":      func(v map[string]any) { delete(cell(v), "kills") },
		"schema 2":           func(v map[string]any) { v["schema"] = 2 },
		"undated version":    func(v map[string]any) { v["version"] = "1" },
		"version date":       func(v map[string]any) { v["version"] = "2026-12-21.1" },
		"bad fetched date": func(v map[string]any) {
			v["source"].(map[string]any)["fetchedUtc"] = "2026-13-40"
			v["version"] = "2026-13-40.1"
		},
		"no source name":    func(v map[string]any) { v["source"].(map[string]any)["name"] = " " },
		"plain http source": func(v map[string]any) { v["source"].(map[string]any)["url"] = "http://example.invalid" },
		"dps metric":        func(v map[string]any) { cell(v)["metric"] = "dps" },
		"unknown profile":   func(v map[string]any) { cell(v)["profile"] = "WARRIOR.unknown" },
		"empty profile":     func(v map[string]any) { cell(v)["profile"] = "" },
		"encounter 0":       func(v map[string]any) { cell(v)["encounterId"] = 0 },
		"negative median":   func(v map[string]any) { cell(v)["median"] = -0.1 },
		"median 1":          func(v map[string]any) { cell(v)["median"] = 1.0 },
		"negative kills":    func(v map[string]any) { cell(v)["kills"] = -1 },
		"duplicate cell": func(v map[string]any) {
			v["cells"] = append(v["cells"].([]any), map[string]any{"encounterId": 3486, "profile": "WARRIOR.protection", "metric": "avoided", "median": 0.31, "kills": 20})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := meleeFixture(t)
			edit(v)
			raw, _ := json.Marshal(v)
			_, err := cfg.LoadFS(meleeFiles(t, w3Rules(t), raw))
			if err == nil || !errors.Is(err, cfg.ErrMeleeBaseline) {
				t.Fatalf("%s: err = %v, want ErrMeleeBaseline", name, err)
			}
		})
	}
	raw, _ := json.Marshal(meleeFixture(t))
	for name, b := range map[string][]byte{
		"two values":    append(append([]byte{}, raw...), []byte(" {}")...),
		"duplicate key": []byte(strings.Replace(string(raw), `"schema":1`, `"schema":2,"schema":1`, 1)),
		"not json":      []byte("nope"),
	} {
		if _, err := cfg.LoadFS(meleeFiles(t, w3Rules(t), b)); err == nil || !errors.Is(err, cfg.ErrMeleeBaseline) {
			t.Errorf("%s: err = %v, want ErrMeleeBaseline", name, err)
		}
	}
	// No tank_survival rule: nothing could read the cells, so the file is refused.
	rules := w3Rules(t)
	delete(rules["scoring.json"], "tank_survival")
	if _, err := cfg.LoadFS(meleeFiles(t, rules, raw)); err == nil || !errors.Is(err, cfg.ErrMeleeBaseline) {
		t.Errorf("no policy: err = %v, want ErrMeleeBaseline", err)
	}
}

// WithMelee lays cached melee bytes on a loaded config (the app's hosted
// cache), checked against that config's own rules; the original is untouched.
func TestMelee_WithMeleeOnALoadedConfig(t *testing.T) {
	t.Parallel()
	raw, _ := json.Marshal(meleeFixture(t))
	base, err := cfg.LoadFS(meleeFiles(t, w3Rules(t), nil))
	if err != nil {
		t.Fatal(err)
	}
	c, err := base.WithMelee(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := c.MeleeCell(3486, "WARRIOR.protection", "avoided"); !ok || got != 0.3 {
		t.Fatalf("WithMelee cell = %v, %v", got, ok)
	}
	if s := c.Snapshot(); s.Melee == nil || len(s.Melee.Cells) != 5 {
		t.Fatal("snapshot lost the melee cells")
	}
	if base.Melee != nil || base.Snapshot().Melee != nil {
		t.Fatal("WithMelee changed the original")
	}
	if _, err := base.WithMelee([]byte(`{"schema":2}`)); !errors.Is(err, cfg.ErrMeleeBaseline) {
		t.Fatalf("bad bytes: %v", err)
	}
}
