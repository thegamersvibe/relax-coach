package cfg

import (
	"testing"
)

// Specs are talent-tree names only; a card for a spec id the app has no
// profile for can never apply to a player, so it is left out rather than
// refusing the document (the site may still list an id the app removed).
func TestHostedSpecCardForAnUnknownProfileIsLeftOut(t *testing.T) {
	doc := &HostedRules{Roles: map[string]HostedCard{}, Specs: map[string]HostedCard{}}
	var card HostedCard
	card.Food = true
	for _, r := range hostedVocab.Roles {
		doc.Roles[r] = HostedCard{}
	}
	doc.Specs["WARRIOR.fury"] = card
	doc.Specs["SHAMAN.enhancement_tank"] = card
	got := hostedCards(doc, PrepRules{}, func(id string) bool { return id == "WARRIOR.fury" })
	if len(got.Specs) != 1 || !got.Specs["WARRIOR.fury"].Food.Required {
		t.Fatalf("spec cards %+v", got.Specs)
	}
	if len(got.Roles) != len(hostedVocab.Roles) {
		t.Fatalf("role cards %+v", got.Roles)
	}
}
