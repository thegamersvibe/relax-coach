package compare

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// #186: Compare reads each ranked night's parts with the run kind it was
// scored with. A run labelled dungeon or left unlabelled can still carry
// ranks (its fights admitted as raid fights), and there a progress wipe
// weighs the flat wipe_weight (1/2), not a kill. P3, ranked 4th of 4 and
// named top by the officer, deals 10 in the wipe and 70 in the kill: his
// output part is (10/2 + 70) / 1.5 = 50 outside a raid, (10 + 70) / 2 = 40
// in one.
func TestCompareReadsPartsWithTheRunKind(t *testing.T) {
	ns, roster, _ := fixture(4)
	fights := []model.Fight{
		{ID: "wipe", EncounterID: 7, Boss: true, Success: model.Some(0), StartMs: 0, EndMs: 60000},
		{ID: "boss", EncounterID: 7, Boss: true, Success: model.Some(1), StartMs: 100000, EndMs: 160000},
	}
	for i := range ns {
		wipe := int64(700)
		if i == 3 {
			wipe = 100
		}
		ns[i].Fights = []model.FightScore{
			{FightID: "wipe", PlayerID: ns[i].PlayerID, Role: "dps", Tenths: model.Some(wipe), Parts: []model.Part{{Name: "output", Tenths: model.Some(wipe)}}},
			{FightID: "boss", PlayerID: ns[i].PlayerID, Role: "dps", Tenths: model.Some(700), Parts: []model.Part{{Name: "output", Tenths: model.Some(700)}}},
		}
	}
	c := config(t)
	f := officer(roster[3].Name, roster[0].Name)
	for _, tc := range []struct {
		name string
		kind model.RunKind
		want *big.Rat
	}{
		{"dungeon", model.RunDungeon, big.NewRat(50, 1)},
		{"unknown", model.RunUnknown, big.NewRat(50, 1)},
		{"raid", model.RunRaid, big.NewRat(40, 1)},
	} {
		got, err := Compare(ns, roster, c, f, tc.kind, fights)
		if err != nil || len(got.Top) != 1 || got.Top[0].Verdict != "disagreement" || got.Top[0].Part == nil {
			t.Fatalf("%s: %+v %v", tc.name, got, err)
		}
		if p := got.Top[0].Part; p.Name != "output" || p.Score.Cmp(tc.want) != 0 {
			t.Fatalf("%s: part %s score %v, want output %v", tc.name, p.Name, p.Score, tc.want)
		}
	}
}
