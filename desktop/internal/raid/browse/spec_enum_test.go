package browse

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The wire "spec" enum mirrors the site reader (pinned by the site-schema
// snapshot), so every spec id the rules can publish must be in it. The five
// gearing styles the owner ruled are not specs are gone from the rules, but
// stay in the enum until the site narrows its reader and the snapshot is
// repinned together with schema.json; the app never emits them meanwhile.
func TestWireSpecEnumCoversRuleSpecs(t *testing.T) {
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	var rules map[string]wireRule
	if err := json.Unmarshal(schemaData, &rules); err != nil {
		t.Fatal(err)
	}
	wire := map[string]bool{}
	for _, id := range rules["spec"].Enum {
		wire[id] = true
	}
	for _, p := range c.Specs.Profiles {
		if !wire[p.ID] {
			t.Errorf("%s: rules spec the wire enum refuses", p.ID)
		}
		delete(wire, p.ID)
	}
	var surplus []string
	for id := range wire {
		surplus = append(surplus, id)
	}
	sort.Strings(surplus)
	pending := []string{"MAGE.battlemage_arcane", "MAGE.battlemage_fire", "MAGE.battlemage_frost", "PALADIN.shockadin", "SHAMAN.enhancement_tank"}
	if !reflect.DeepEqual(surplus, pending) {
		t.Fatalf("wire enum beyond the rules=%v want exactly the site-pending %v", surplus, pending)
	}
}
