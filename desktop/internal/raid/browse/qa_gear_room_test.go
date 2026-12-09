package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"slices"
	"testing"
)

func TestQAExistingGearPartSurvives(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	info := &model.Combatant{PlayerID: p.ID}
	c := AuraConfig{}
	id := int64(21564)
	c.RaidBuffs = append(c.RaidBuffs, AuraSpell{SpellID: id, Name: "Synthetic buff", Category: "class", Evidence: "QA", Ticked: false})
	info.Auras = append(info.Auras, model.Aura{SpellID: id, CasterID: p.ID, Stacks: 1})
	f.Combatants = []model.Combatant{*info}
	f.Events = append([]model.Event{{TimeMs: f.StartMs, Kind: model.CombatantInfo, Info: info}}, f.Events...)
	rebind(t, &in)
	w, err := NewAuras(c)
	if err != nil {
		t.Fatal(err)
	}
	gear := registeredExtra{"gear", GearExtra{}}
	old, err := encode(in, limits, registeredExtra{"auras", Auras{}}, gear)
	if err != nil || !slices.Equal(keptKinds(old), []string{"auras", "gear"}) {
		t.Fatalf("control %v %v", err, keptKinds(old))
	}
	current, err := encode(in, limits, registeredExtra{"auras", w}, gear)
	if err != nil {
		t.Fatal(err)
	}
	bound := old.Manifest.TotalBytes
	got, err := encode(in, roomBounds(bound), registeredExtra{"auras", w}, gear)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("legacy budget=%d, uncapped size=%d, retained=%v", bound, current.Manifest.TotalBytes, keptKinds(got))
	if !slices.Contains(keptKinds(got), "gear") {
		t.Fatal("previously included gear omitted")
	}
}
