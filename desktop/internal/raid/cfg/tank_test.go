package cfg_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestPrimaryTankSpecsFromProfiles(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	want := []string{"WARRIOR.protection", "PALADIN.protection", "SHAMAN.enhancement_tank", "DRUID.bear"}
	got := c.PrimaryTankSpecs()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tank-capable profiles=%v want %v", got, want)
	}
	got[0] = "MAGE.frost"
	c.Specs.Profiles[2].Roles = []string{"dps"}
	if !reflect.DeepEqual(c.PrimaryTankSpecs(), want) {
		t.Fatal("caller modified validated tank capabilities")
	}
	dir := copyData(t)
	change(t, dir, "specs.json", func(d map[string]any) { d["profiles"].([]any)[2].(map[string]any)["roles"] = []any{"dps", "tank"} })
	if got := load(t, dir).PrimaryTankSpecs(); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("role config ignored: %v", got)
	}
}

// Ruling: a known spec refuses tank only if it can never tank. tank_capable is
// data in specs.json, strictly validated (nonempty, known profile ids, unique).
func TestTankCapableSpecsFromConfig(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	want := []string{"WARRIOR.arms", "WARRIOR.fury", "WARRIOR.protection", "PALADIN.protection",
		"SHAMAN.enhancement", "SHAMAN.enhancement_tank", "DRUID.feral", "DRUID.bear"}
	got := c.TankCapableSpecs()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tank_capable=%v want %v", got, want)
	}
	got[0] = "MAGE.frost"
	c.Specs.TankCapable[1] = "MAGE.fire"
	if !reflect.DeepEqual(c.TankCapableSpecs(), want) {
		t.Fatal("caller modified validated tank_capable")
	}
	if got := (&cfg.Config{Specs: cfg.Specs{TankCapable: []string{"MAGE.frost"}}}).TankCapableSpecs(); !reflect.DeepEqual(got, []string{"MAGE.frost"}) {
		t.Fatalf("caller-constructed config ignored: %v", got)
	}
	dir := copyData(t)
	change(t, dir, "specs.json", func(d map[string]any) { d["tank_capable"] = []any{"MAGE.frost", "WARRIOR.arms"} })
	if got := load(t, dir).TankCapableSpecs(); !reflect.DeepEqual(got, []string{"MAGE.frost", "WARRIOR.arms"}) {
		t.Fatalf("tank_capable config ignored: %v", got)
	}
	for _, tc := range []struct {
		name  string
		value any
		err   string
	}{
		{"unknown profile", []any{"WARRIOR.arms", "WARRIOR.gladiator"}, `tank_capable[1]: unknown/duplicate profile "WARRIOR.gladiator"`},
		{"spec word alone", []any{"protection"}, `tank_capable[0]: unknown/duplicate profile "protection"`},
		{"letter case", []any{"warrior.arms"}, `tank_capable[0]: unknown/duplicate profile "warrior.arms"`},
		{"duplicate", []any{"WARRIOR.arms", "WARRIOR.fury", "WARRIOR.arms"}, `tank_capable[2]: unknown/duplicate profile "WARRIOR.arms"`},
		{"empty", []any{}, "specs.json: tank_capable: empty"},
		{"null", nil, "tank_capable cannot be null"},
		{"not a list", "WARRIOR.arms", "tank_capable"},
		{"not strings", []any{1}, "tank_capable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "specs.json", func(d map[string]any) { d["tank_capable"] = tc.value })
			_, err := cfg.Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("error=%v want %q", err, tc.err)
			}
		})
	}
	for _, key := range []string{"tank_capable", "Tank_capable"} {
		dir := copyValidationData(t)
		change(t, dir, "specs.json", func(d map[string]any) {
			v := d["tank_capable"]
			delete(d, "tank_capable")
			if key != "tank_capable" {
				d[key] = v
			}
		})
		if _, err := cfg.Load(dir); err == nil || !strings.Contains(strings.ToLower(err.Error()), "tank_capable") {
			t.Fatalf("key %q: error=%v", key, err)
		}
	}
	// The trimmed validation sample keeps only its own warrior entries.
	if got := load(t, copyValidationData(t)).TankCapableSpecs(); !reflect.DeepEqual(got, want[:3]) {
		t.Fatalf("validation sample tank_capable=%v", got)
	}
}

func TestTankMeleeShareConfig(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	data, err := json.Marshal(c.Scoring.Fights)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if got := fields["tank_min_melee_damage_share"]; got != .20 {
		t.Fatalf("tank melee damage share = %v, want 0.20", got)
	}
	for _, value := range []any{nil, 0, -0.1, 1.01, .20, 1} {
		dir := copyData(t)
		change(t, dir, "scoring.json", func(d map[string]any) { d["fights"].(map[string]any)["tank_min_melee_damage_share"] = value })
		_, err := cfg.Load(dir)
		valid := value == .20 || value == 1
		if (err == nil) != valid {
			t.Errorf("share=%v: error=%v", value, err)
		}
	}
	dir := copyData(t)
	change(t, dir, "scoring.json", func(d map[string]any) { delete(d["fights"].(map[string]any), "tank_min_melee_damage_share") })
	if _, err := cfg.Load(dir); err == nil {
		t.Fatal("missing melee share accepted")
	}
}
