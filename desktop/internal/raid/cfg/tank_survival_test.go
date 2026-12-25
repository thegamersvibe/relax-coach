package cfg_test

import (
	"encoding/json"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// W3 tank scoring (1.9.13): scoring.json "tank_survival"
// holds the tank's mechanics split (B+1, ruled 15 Dec: deaths 50, avoidable
// 30, boss swings avoided 10, crits and crushing blows 10) and the shrink
// bar X (B+7: k = (1 - p) / X^2, X = 0.20). A bad value fails closed.

// w3Rules is the class sample of the shipped rules with the ruled W3 block added (the shipped
// scoring.json gets it with the scoring bump, once the cell decisions are in).
func w3Rules(t *testing.T) map[string]map[string]any {
	t.Helper()
	rules := sampleRules(t)
	rules["scoring.json"]["tank_survival"] = map[string]any{
		"mechanics_weights": map[string]any{"deaths": 50.0, "avoidable": 30.0, "boss_avoided": 10.0, "boss_crit_crush": 10.0},
		"shrink_x":          0.2,
		"min_cell_kills":    15.0,
	}
	return rules
}

func TestTankSurvival_Admitted(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{}
	for name, v := range w3Rules(t) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Scoring.TankSurvival
	if p == nil {
		t.Fatal("scoring.json: tank_survival not read")
	}
	want := map[string]float64{"deaths": 50, "avoidable": 30, "boss_avoided": 10, "boss_crit_crush": 10}
	if len(p.MechanicsWeights) != len(want) {
		t.Fatalf("mechanics_weights = %v, want %v", p.MechanicsWeights, want)
	}
	for k, v := range want {
		if p.MechanicsWeights[k] != v {
			t.Fatalf("mechanics_weights = %v, want %v", p.MechanicsWeights, want)
		}
	}
	if p.ShrinkX != 0.2 {
		t.Fatalf("shrink_x = %v, want 0.2", p.ShrinkX)
	}
	// A snapshot copy is detached.
	s := c.Snapshot()
	s.Scoring.TankSurvival.MechanicsWeights["deaths"] = 1
	s.Scoring.TankSurvival.ShrinkX = 0.5
	if c.Scoring.TankSurvival.MechanicsWeights["deaths"] != 50 || c.Scoring.TankSurvival.ShrinkX != 0.2 {
		t.Fatal("Snapshot shares tank_survival with the loaded config")
	}
	// Scoring 1.10.4 ships the ruled block, inert until melee cells are read
	// (score.MeleeCellsReady); 1.10.3 moved for the 3489 melee unit and 1.10.4
	// for the lone tank with an outside cell, neither for W3.
	shipped := load(t, seedDir).Scoring
	if shipped.Version != "1.14.0" || shipped.TankSurvival == nil || shipped.TankSurvival.ShrinkX != 0.2 || shipped.TankSurvival.MinCellKills != 15 || len(shipped.TankSurvival.MechanicsWeights) != 4 {
		t.Fatalf("shipped scoring %s tank_survival = %+v", shipped.Version, shipped.TankSurvival)
	}
	for k, v := range want {
		if shipped.TankSurvival.MechanicsWeights[k] != v {
			t.Fatalf("shipped mechanics_weights = %v, want %v", shipped.TankSurvival.MechanicsWeights, want)
		}
	}
}

func TestTankSurvival_Refusals(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(map[string]any){
		"zero x":          func(p map[string]any) { p["shrink_x"] = 0 },
		"negative x":      func(p map[string]any) { p["shrink_x"] = -0.2 },
		"x above one":     func(p map[string]any) { p["shrink_x"] = 1.01 },
		"missing x":       func(p map[string]any) { delete(p, "shrink_x") },
		"sum 90":          func(p map[string]any) { p["mechanics_weights"].(map[string]any)["boss_crit_crush"] = 0.0 },
		"sum 110":         func(p map[string]any) { p["mechanics_weights"].(map[string]any)["deaths"] = 60.0 },
		"missing measure": func(p map[string]any) { delete(p["mechanics_weights"].(map[string]any), "boss_avoided") },
		"unknown measure": func(p map[string]any) { p["mechanics_weights"].(map[string]any)["boss_swings"] = 0.0 },
		"renamed measure": func(p map[string]any) {
			m := p["mechanics_weights"].(map[string]any)
			delete(m, "boss_avoided")
			// The four the split reads still sum to 100: only the name check refuses it.
			m["boss_swings"], m["boss_crit_crush"] = 0.0, 20.0
		},
		"min_cell_kills 0":    func(p map[string]any) { p["min_cell_kills"] = 0.0 },
		"min_cell_kills gone": func(p map[string]any) { delete(p, "min_cell_kills") },
		"negative weight": func(p map[string]any) {
			m := p["mechanics_weights"].(map[string]any)
			m["deaths"], m["avoidable"] = -10.0, 90.0
		},
		"weight above 100": func(p map[string]any) {
			m := p["mechanics_weights"].(map[string]any)
			m["deaths"], m["avoidable"] = 110.0, -30.0
		},
		"unknown key":       func(p map[string]any) { p["k"] = 17.5 },
		"null weights":      func(p map[string]any) { p["mechanics_weights"] = nil },
		"missing weights":   func(p map[string]any) { delete(p, "mechanics_weights") },
		"weights not a map": func(p map[string]any) { p["mechanics_weights"] = []any{} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rules := w3Rules(t)
			p, ok := rules["scoring.json"]["tank_survival"].(map[string]any)
			if !ok {
				t.Fatal("scoring.json: no tank_survival")
			}
			change(p)
			if err := loadDruidRules(t, rules); err == nil {
				t.Fatalf("%s admitted", name)
			}
		})
	}
	// Absent: an older rule set loads; W3 then has nothing to score with.
	rules := w3Rules(t)
	delete(rules["scoring.json"], "tank_survival")
	if err := loadDruidRules(t, rules); err != nil {
		t.Fatalf("absent tank_survival refused: %v", err)
	}
}
