package result

import (
	"strings"
	"testing"
)

func TestNightClassConflictIsUnknown(t *testing.T) {
	in := example()
	second := in.Fights[0]
	second.ID = strings.Repeat("b", 64)
	second.StartMs += 120000
	second.EndMs += 120000
	second.Classes = map[string]string{in.Roster[0].ID: "WARRIOR"}
	second.Specs = map[string]string{in.Roster[0].ID: "WARRIOR.fury"}
	in.Fights = append(in.Fights, second)
	file, err := Encode(in)
	v := decodeFile(t, file, err)
	player := obj(obj(v["players"])[in.Roster[0].Name])
	if player["class"] != nil {
		t.Fatal("conflicting fight classes selected last class")
	}
	if obj(obj(player["fights"])[second.ID])["specId"] != "WARRIOR.fury" || v["formatVersion"] != float64(1) {
		t.Fatal("per-fight spec or unchanged night version lost")
	}
}
