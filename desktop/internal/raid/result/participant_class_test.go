package result

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestPlayerProjectionRequiresParticipantIdentity(t *testing.T) {
	in := example()
	p := in.Roster[0]
	other := in.Fights[0]
	other.ID = "other-fight"
	other.Players = []model.Actor{{ID: "Player-other", Name: "Other-Example"}}
	other.Classes = map[string]string{p.ID: "WARRIOR"}
	other.Specs = map[string]string{p.ID: "WARRIOR.arms"}
	in.Fights = append(in.Fights, other)
	row := playerObject(p, in, in.Fights)
	if row["class"] != "MAGE" {
		t.Fatal("borrowed nonparticipant class")
	}
	if _, ok := row["fights"].(object)[other.ID]; ok {
		t.Fatal("invented a nonparticipant fight row")
	}
}
