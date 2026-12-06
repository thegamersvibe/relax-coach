package result

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestNightDeathOwnersRequirePublishedParticipants(t *testing.T) {
	for _, scope := range []string{"outsider", "absent-member", "participant"} {
		t.Run(scope, func(t *testing.T) {
			in := example()
			victim, owner := in.Roster[0], in.Roster[1]
			if scope == "outsider" {
				owner = model.Actor{ID: "Player-invented-outsider-healer", Name: "InventedOutsideHealer-Example"}
				in.Roster = append(in.Roster, owner)
			}
			trash := model.Fight{ID: "trash:1", StartMs: in.Fights[0].EndMs + 10000, EndMs: in.Fights[0].EndMs + 11000, Players: []model.Actor{victim}}
			if scope != "absent-member" {
				trash.Players = append(trash.Players, owner)
			}
			in.Fights = append(in.Fights, trash)
			in.Deaths = []model.Death{{Player: victim, FightID: trash.ID, TimeMs: trash.StartMs + 1, Cause: model.CauseUnhealed, Confidence: "high", OwnerKind: model.OwnerHealers, Owners: []string{owner.Name}}}
			before := in.Deaths[0]
			file, err := Encode(in)
			doc := decodeFile(t, file, err)
			row := obj(obj(obj(doc["players"])[victim.Name])["deaths"].([]any)[0])
			if scope == "participant" {
				if row["cause"] != "unhealed" || row["ownerKind"] != model.OwnerHealers || !reflect.DeepEqual(row["owners"], []any{owner.Name}) {
					t.Fatal("qualified attribution changed", row)
				}
			} else if row["cause"] != "unresolved" || row["confidence"] != "low" || row["ownerKind"] != model.OwnerUndecided || len(row["owners"].([]any)) != 0 {
				t.Fatal("nonparticipant retained as death owner", row)
			}
			if !reflect.DeepEqual(in.Deaths[0], before) {
				t.Fatal("caller death mutated")
			}
		})
	}
}
