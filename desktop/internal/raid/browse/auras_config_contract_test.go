package browse

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestAurasConfigRefusals(t *testing.T) {
	base, err := os.ReadFile("../../../../rules/raid/consumable-spells.json")
	if err != nil {
		t.Fatal(err)
	}
	raid, err := os.ReadFile("../../../../rules/raid/raid-buffs.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]string{
		"unknown":          strings.Replace(string(base), `"ticked": false`, `"surprise": true, "ticked": false`, 1),
		"missing_tick":     strings.Replace(string(base), ",\n      \"ticked\": false", "", 1),
		"null_tick":        strings.Replace(string(base), `"ticked": false`, `"ticked": null`, 1),
		"duplicate":        strings.Replace(string(base), `"ticked": false`, `"ticked": true, "ticked": false`, 1),
		"trailing":         string(base) + "{}",
		"invalid_category": strings.Replace(string(base), `"category": "elixir"`, `"category": "invalid"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if b == string(base) {
				t.Fatal("invalid test mutation")
			}
			_, err := LoadAuraConfig(fstest.MapFS{"consumable-spells.json": {Data: []byte(b)}, "raid-buffs.json": {Data: raid}})
			if err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
	if _, err := LoadAuraConfig(fstest.MapFS{}); err == nil {
		t.Fatal("missing accepted")
	}
}
func TestAurasPartialMissingAndTailCast(t *testing.T) {
	n, f := auraFixture()
	f.Partial = true
	w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{{SpellID: 1, Name: "Synthetic Potion", Category: "potion", Evidence: "synthetic", Ticked: true}}})
	if err != nil {
		t.Fatal(err)
	}
	e := auraEvent(f.EndMs+1, model.CastSuccess, n.Players[0], 1)
	e.Src = n.Players[0]
	f.Events = []model.Event{e}
	d, _ := writeAuraTest(t, w, n, f)
	for _, r := range d.Consumables {
		if r.State != "unknown" {
			t.Fatal("partial/tail inferred use", r)
		}
	}
	f.Partial = false
	d, _ = writeAuraTest(t, w, n, f)
	for _, r := range d.Consumables {
		if r.Category == "potion" && r.State != "none" {
			t.Fatal("tail counted", r)
		}
	}
}
