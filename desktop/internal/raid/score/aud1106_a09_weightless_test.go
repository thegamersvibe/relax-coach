package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A retained measurement with no night weight is neither a numeric night
// value nor evidence that the scorer never built this part. Unlike Kills
// only, a zero weight by itself does not filter the fight out of Counts.
func TestA09WeightlessMeasurement(t *testing.T) {
	c := manaConfig(t)
	c.Scoring.Night.ProgressRule = "off"
	c.Scoring.Night.WipeWeight = 0
	c.Scoring.Night.TrashShare = 0
	for _, boss := range []bool{true, false} {
		fights := []model.Fight{{ID: "kill", Boss: true, Success: model.Some(1)}, {ID: "other", Boss: boss, Success: model.Some(0)}}
		output := model.Part{Name: "output", Tenths: model.Some(800), Coverage: 100}
		row := model.NightScore{Fights: []model.FightScore{
			{FightID: "kill", Role: "healer", Parts: []model.Part{output, {Name: "utility", NotBuilt: true}}},
			{FightID: "other", Role: "healer", Parts: []model.Part{output, {Name: "utility", Tenths: model.Some(1000), Coverage: 100}}},
		}}
		summary, err := score.NightRoleParts(model.RunRaid, fights, row, c)
		if err != nil {
			t.Fatal(err)
		}
		table, _ := pipeline.NightParts(summary, c)
		if summary.Parts["utility"] != nil || !slices.Equal(row.ExcludedParts(), summary.ExcludedParts) || len(summary.ExcludedParts) != 0 || table[3].Score != "not counted" {
			t.Errorf("boss=%t: header %v vs table exclusions %v, Utility %+v", boss, row.ExcludedParts(), summary.ExcludedParts, table[3])
		}
	}
}
