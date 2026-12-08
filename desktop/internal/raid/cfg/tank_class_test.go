package cfg_test

import (
	"reflect"
	"testing"
)

// Ruling: on raid runs a player whose spec is unknown becomes a tank from the
// melee share only when his CLASS can tank. The class list is data: the
// classes of the specs.json tank_capable profiles (warrior, paladin, shaman,
// druid in the seed), never a list in code. Hunters, rogues, mages, priests
// and warlocks have no tank_capable spec.
func TestTankCapableClassesFromTankCapableSpecs(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	want := []string{"WARRIOR", "PALADIN", "SHAMAN", "DRUID"}
	got := c.TankCapableClasses()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tank-capable classes=%v want %v", got, want)
	}
	got[0] = "HUNTER"
	if !reflect.DeepEqual(c.TankCapableClasses(), want) {
		t.Fatal("caller modified validated tank-capable classes")
	}
	dir := copyData(t)
	change(t, dir, "specs.json", func(d map[string]any) { d["tank_capable"] = []any{"MAGE.frost", "WARRIOR.arms", "WARRIOR.fury"} })
	if got := load(t, dir).TankCapableClasses(); !reflect.DeepEqual(got, []string{"MAGE", "WARRIOR"}) {
		t.Fatalf("tank-capable classes do not follow tank_capable: %v", got)
	}
}
