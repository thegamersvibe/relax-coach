package browse

import (
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestPackUsesNightParticipants(t *testing.T) {
	in := sample(t)
	member := in.Result.Roster[0]
	visitor := mt.Player("InventedTrashOnly-Example")
	in.Result.Roster = append(in.Result.Roster, visitor)
	trash := in.Result.Fights[0]
	trash.ID, trash.Boss, trash.StartMs, trash.EndMs = trash.ID+":1", false, 30000, 40000
	trash.Players = []model.Actor{member, visitor}
	trash.Events = []model.Event{mt.At(31000).Src(visitor).Dst(member).Heal(99, 0).Build()}
	in.Result.Fights = append(in.Result.Fights, trash)
	empty := trash
	empty.ID, empty.Players = trash.ID+":2", nil
	in.Result.Fights = append(in.Result.Fights, empty)
	rebind(t, &in)
	pack, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	root := obj(t, pack.Parts[0].JSON)
	if len(root["players"].([]any)) != 1 || len(root["fights"].([]any)) != 2 {
		t.Fatal("pack reintroduced a non-night player or an empty fight")
	}
	for _, part := range pack.Parts[1:] {
		f := obj(t, part.JSON)
		if len(f["players"].([]any)) != 1 {
			t.Fatal("trash-only member has a night-indexed row")
		}
	}
}

func TestPackExcludesPetOfNonparticipant(t *testing.T) {
	in := sample(t)
	visitor := mt.Player("InventedNonparticipant-Example")
	companion := mt.Pet("InventedVisitorCompanion", visitor)
	f := &in.Result.Fights[0]
	f.Owners = map[string]string{companion.ID: visitor.ID}
	f.Events = append(f.Events, mt.At(12000).Src(companion).Dst(f.Events[0].Dst).Damage(900, -1).Build())
	rebind(t, &in)
	pack, err := Encode(in)
	if err != nil {
		t.Fatal("known owner outside participants must not refuse pack", err)
	}
	fight := obj(t, pack.Parts[1].JSON)
	if len(fight["players"].([]any)) != 1 {
		t.Fatal("nonparticipant pet received a player or unowned row")
	}
}

// Night membership may only hide known outsiders: a pet owner on the run
// roster must still take part in the fight, as before the outsider rule.
func TestPackRefusesRosterPetOwnerAbsentFromFight(t *testing.T) {
	in := sample(t)
	absent := mt.Player("InventedAbsentOwner-Example")
	companion := mt.Pet("InventedAbsentCompanion", absent)
	in.Result.Roster = append(in.Result.Roster, absent)
	f := &in.Result.Fights[0]
	f.Owners = map[string]string{companion.ID: absent.ID}
	f.Events = append(f.Events, mt.At(12000).Src(companion).Dst(f.Events[0].Dst).Damage(900, -1).Build())
	rebind(t, &in)
	if _, err := Encode(in); err == nil || err.Error() != "browse: pet owner absent from fight" {
		t.Fatalf("roster owner absent from its pet's fight was accepted: %v", err)
	}
}

// The fight writer skips only a known run player outside the night roster; a
// night member or an unknown player without a night index still refuses.
func TestFightRefusesMemberMissingFromNightIndex(t *testing.T) {
	in := sample(t)
	var doc document
	if err := json.Unmarshal(in.NightFile.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	member := in.Result.Fights[0].Players[0]
	visitor := mt.Player("InventedKnownVisitor-Example")
	trash := in.Result.Fights[0]
	trash.Boss, trash.Players = false, []model.Actor{member, visitor}
	for name, tc := range map[string]struct {
		roster []model.Actor
		index  map[string]int
		ok     bool
	}{
		"member missing from index":  {[]model.Actor{member, visitor}, map[string]int{}, false},
		"player missing from roster": {[]model.Actor{member}, map[string]int{member.ID: 0}, false},
		"known outsider skipped":     {[]model.Actor{member, visitor}, map[string]int{member.ID: 0}, true},
	} {
		run := in
		run.Result.Roster = tc.roster
		run.Result.Fights = []model.Fight{in.Result.Fights[0], trash}
		_, _, err := fight(run, doc, doc.Fights[0], trash, []model.Actor{member}, tc.index)
		if tc.ok != (err == nil) || !tc.ok && err.Error() != "browse: fight player absent from roster" {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
