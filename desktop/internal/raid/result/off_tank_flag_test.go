package result

import (
	"reflect"
	"testing"
)

// 1.9.11 R2: offTank is an in-app fight flag. The night file keeps its closed
// fight-flag list, so Encode drops it before validating and building the
// file; the file check never sees it and still refuses it.
func TestOffTankFlagStaysOutOfNightFile(t *testing.T) {
	in := example()
	in.Scores[0].Fights[0].Flags = []string{"lowConfidenceFight", "offTank"}
	file, err := Encode(in)
	v := decodeFile(t, file, err)
	player := obj(obj(v["players"])[in.Roster[0].Name])
	fight := obj(obj(player["fights"])[in.Fights[0].ID])
	if !reflect.DeepEqual(fight["flags"], []any{"lowConfidenceFight"}) {
		t.Fatalf("fight flags = %v, want [lowConfidenceFight]", fight["flags"])
	}
	if !reflect.DeepEqual(in.Scores[0].Fights[0].Flags, []string{"lowConfidenceFight", "offTank"}) {
		t.Fatalf("caller's flags changed: %v", in.Scores[0].Fights[0].Flags)
	}
	// The night-file check itself still refuses the flag.
	if err := validate(in); err == nil {
		t.Fatal("validate accepted offTank")
	}
}
