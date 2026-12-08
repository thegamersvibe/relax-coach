package browse

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestAurasConfigStates(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	q := mt.Player("Example Birch")
	n.Players = append(n.Players, q)
	f.Players = append(f.Players, q)
	config := AuraConfig{Consumables: []AuraSpell{
		{SpellID: 10, Name: "Synthetic Elixir", Category: "elixir", Evidence: "synthetic", Ticked: true},
		{SpellID: 11, Name: "Synthetic Potion", Category: "potion", Evidence: "synthetic", Ticked: true},
		{SpellID: 12, Name: "Synthetic Oil", Category: "weapon_treatment", Evidence: "synthetic", Ticked: true},
		{SpellID: 13, Name: "Synthetic Scroll", Category: "scroll", Evidence: "synthetic", Ticked: false},
		{SpellID: 25804, Name: "Rumsey Rum Black Label", Category: "other", Evidence: "synthetic", Ticked: true},
	}, RaidBuffs: []AuraSpell{{SpellID: 14, Name: "Synthetic Raid Buff", Category: "class", Evidence: "synthetic", Ticked: true}}}
	w, err := NewAuras(config)
	if err != nil {
		t.Fatal(err)
	}
	f.Events = []model.Event{auraEvent(2000, model.AuraApplied, p, 10), auraEvent(2000, model.AuraApplied, p, 11), auraEvent(3000, model.CastSuccess, q, 11), auraEvent(4000, model.CastStart, q, 12), auraEvent(6000, model.CastSuccess, p, 12), auraEvent(2000, model.AuraApplied, p, 14)}
	for i := range f.Events {
		if f.Events[i].Kind == model.CastSuccess || f.Events[i].Kind == model.CastStart {
			f.Events[i].Src = f.Events[i].Dst
		}
	}
	// Mutating caller config cannot change an already constructed writer.
	config.Consumables[0].Ticked = false
	d, _ := writeAuraTest(t, w, n, f)
	want := map[string][2]string{"flask": {"unknown", "unknown"}, "elixir": {"active", "none"}, "food": {"unknown", "unknown"}, "potion": {"none", "used"}, "weapon_treatment": {"used", "unknown"}, "reagent": {"unknown", "unknown"}, "scroll": {"unknown", "unknown"}, "other": {"unknown", "unknown"}}
	if len(d.Consumables) != 16 {
		t.Fatalf("grid: %+v", d.Consumables)
	}
	for _, r := range d.Consumables {
		if r.State != want[r.Category][r.Player] {
			t.Fatalf("wrong state: %+v", r)
		}
		if (r.Category == "flask" || r.Category == "scroll") && r.Spell != nil {
			t.Fatal("unticked counted")
		}
	}
	if len(d.RaidBuffs) != 1 || d.RaidBuffs[0].Have != 1 || d.RaidBuffs[0].Of != 2 || !reflect.DeepEqual(d.RaidBuffs[0].Missing, []int{1}) {
		t.Fatalf("coverage: %+v", d.RaidBuffs)
	}
	config.Consumables[4].Category = "elixir"
	if _, err := NewAuras(config); err == nil {
		t.Fatal("alcohol accepted as required category")
	}
}
func TestAurasShippedCandidatesUnticked(t *testing.T) {
	config, err := LoadAuraConfig(os.DirFS("../../../../rules/raid"))
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Consumables) == 0 || len(config.RaidBuffs) == 0 {
		t.Fatal("candidate template missing")
	}
	for _, r := range append(config.Consumables, config.RaidBuffs...) {
		if r.Ticked || r.Evidence == "" || r.Name == "" {
			t.Fatal("enabled/undocumented candidate")
		}
	}
	w, err := NewAuras(config)
	if err != nil {
		t.Fatal(err)
	}
	n, f := auraFixture()
	d, _ := writeAuraTest(t, w, n, f)
	scroll := false
	for _, r := range d.Consumables {
		if r.State != "unknown" || r.Spell != nil {
			t.Fatal("candidate counted")
		}
		scroll = scroll || r.Category == "scroll"
	}
	if !scroll || len(d.RaidBuffs) != 0 {
		t.Fatal("scroll/raid defaults")
	}
	b, err := os.ReadFile("../../../../rules/raid/consumables.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Categories []string }
	if json.Unmarshal(b, &v) != nil {
		t.Fatal("categories")
	}
	found := false
	for _, c := range v.Categories {
		found = found || c == "scroll"
	}
	if !found {
		t.Fatal("scroll absent from canonical category list")
	}
}
