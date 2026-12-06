package cfg_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestTankCapableSpecsFromProfiles(t *testing.T) {
	c := load(t, seedDir)
	want := []string{"WARRIOR.arms", "WARRIOR.fury", "WARRIOR.protection", "PALADIN.retribution", "PALADIN.protection", "SHAMAN.enhancement_tank", "DRUID.feral", "DRUID.bear"}
	got := c.TankCapableSpecs()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tank-capable profiles=%v want %v", got, want)
	}
	got[0] = "MAGE.frost"
	c.Specs.Profiles[0].Roles = []string{"dps"}
	if !reflect.DeepEqual(c.TankCapableSpecs(), want) {
		t.Fatal("caller modified validated tank capabilities")
	}
	dir := copyData(t)
	change(t, dir, "specs.json", func(d map[string]any) { d["profiles"].([]any)[0].(map[string]any)["roles"] = []any{"dps"} })
	if got := load(t, dir).TankCapableSpecs(); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("role config ignored: %v", got)
	}
}

func TestTankMeleeShareConfig(t *testing.T) {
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
