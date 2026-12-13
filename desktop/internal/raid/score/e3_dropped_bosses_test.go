package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// #186: NightRoleParts decides "the bosses all dropped out" with the run kind
// the night was scored with. With wipe_weight 0 and trash_share 0, a dungeon
// or unlabelled night whose kept boss fight is a wipe (weight 0) and whose
// kill dropped out for its core part gives the table to the trash (60). Read
// as a raid, the wipe would weigh a kill: the bosses are not dropped, the
// zero-weight boss group is empty and the zero trash share leaves no part.
// A raid night keeps its wipe at kill weight and shows the wipe's 80.
func TestE3NightRolePartsDroppedBossesUseTheRunKind(t *testing.T) {
	c := config(t)
	c.Scoring.Night.WipeWeight = 0
	c.Scoring.Night.TrashShare = 0
	fights := []model.Fight{
		{ID: "wipe", EncounterID: 7, Boss: true, Success: model.Some(0), StartMs: 0, EndMs: 60000},
		{ID: "kill", EncounterID: 7, Boss: true, Success: model.Some(1), StartMs: 100000, EndMs: 160000},
		{ID: "trash", StartMs: 200000, EndMs: 260000},
	}
	out := func(v int64) []model.Part { return []model.Part{{Name: "output", Tenths: model.Some(v)}} }
	night := model.NightScore{PlayerID: "p", Fights: []model.FightScore{
		{FightID: "wipe", PlayerID: "p", Role: "dps", Tenths: model.Some(800), Parts: out(800)},
		{FightID: "kill", PlayerID: "p", Role: "dps", Tenths: model.Some(500), UnrankedReason: model.CorePartReason("output"), Parts: []model.Part{{Name: "mechanics", Tenths: model.Some(500)}}},
		{FightID: "trash", PlayerID: "p", Role: "dps", Tenths: model.Some(600), Parts: out(600)},
	}}
	for _, tc := range []struct {
		name string
		kind model.RunKind
		want int64
	}{
		{"dungeon", model.RunDungeon, 60},
		{"unknown", model.RunUnknown, 60},
		{"raid", model.RunRaid, 80},
	} {
		sum, err := score.NightRoleParts(tc.kind, fights, night, c)
		if err != nil || sum.Role != "dps" {
			t.Fatalf("%s: %+v %v", tc.name, sum, err)
		}
		if got := sum.Parts["output"]; len(sum.Parts) != 1 || got == nil || got.Cmp(big.NewRat(tc.want, 1)) != 0 {
			t.Fatalf("%s: parts %v, want map[output:%d]", tc.name, sum.Parts, tc.want)
		}
	}
}
