package result

import (
	"errors"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestNightPublishesBossParticipantsOnly(t *testing.T) {
	in := example()
	trashMember := model.Actor{ID: "Player-fixture-trash", Name: "InventedTrashMember-Example"}
	in.Roster = append(in.Roster, trashMember)
	trash := model.Fight{ID: "trash:1", Name: "Invented Pull", StartMs: in.Fights[0].EndMs + 10000, EndMs: in.Fights[0].EndMs + 11000, Players: []model.Actor{in.Roster[0], trashMember}}
	in.Fights = append(in.Fights, trash)
	in.Deaths = []model.Death{{Player: trashMember, FightID: trash.ID, TimeMs: trash.StartMs + 1, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided}}
	before := append([]model.Actor(nil), in.Roster...)
	file, err := Encode(in)
	v := decodeFile(t, file, err)
	players := obj(v["players"])
	if _, ok := players[trashMember.Name]; ok || len(players) != len(in.Fights[0].Players) {
		t.Fatal("non-boss participant published as a night player")
	}
	if len(v["fights"].([]any)) != 2 || !reflect.DeepEqual(in.Roster, before) {
		t.Fatal("populated trash dropped or caller roster changed")
	}
}

func TestNightDropsFightsWithoutParticipants(t *testing.T) {
	in := example()
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	empty := in.Fights[0]
	empty.ID, empty.Players, empty.StartMs = "outsiders-only", nil, empty.StartMs-1000
	in.Fights = append(in.Fights, empty)
	file, err := Encode(in)
	if err != nil || !reflect.DeepEqual(file, base) {
		t.Fatal("empty fight changed the published night or its identity", err)
	}
	in.Fights, in.Scores = []model.Fight{empty}, nil
	if _, err := Encode(in); !errors.Is(err, ErrNoBossFight) {
		t.Fatal("outsiders-only night was published", err)
	}
}
