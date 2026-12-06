package main

import (
	"math"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestRaidTalentImpossibleRanksUnknown(t *testing.T) {
	for _, tc := range []struct {
		name    string
		talents [][3]int64
	}{
		{"rank31", [][3]int64{{105941, 1, 31}}},
		{"rankMaxInt64", [][3]int64{{105941, 1, math.MaxInt64}}},
		{"total300", [][3]int64{{105941, 1, 300}}},
		{"zero", [][3]int64{{105941, 1, 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := raidFightParams(identityConfig(t))
			p.DetailsFor = func(model.Fight) bool { return true }
			r, err := fights.Build(identityEvents(tc.talents), p)
			if err != nil {
				t.Fatal(err)
			}
			if r.Runs[0].TalentRejectedSnapshots != 1 {
				t.Fatal("missing rejected-talent diagnostic")
			}
			f := r.Runs[0].Fights[0]
			id := "Player-0-00000001"
			if f.Classes[id] != "" || f.Specs[id] != "" {
				t.Fatalf("impossible rank published as %s/%s", f.Classes[id], f.Specs[id])
			}
		})
	}
}
