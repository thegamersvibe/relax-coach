package browse

import (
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
