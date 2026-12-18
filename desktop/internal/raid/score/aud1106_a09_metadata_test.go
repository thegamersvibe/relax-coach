package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Both the officer table and night metadata must keep a part measured on
// even one pull. A measured zero is still a measurement.
func TestA09MixedUtility(t *testing.T) {
	c := manaConfig(t)
	fights := []model.Fight{{ID: "one", Boss: true, Success: model.Some(1)}, {ID: "two", Boss: true, Success: model.Some(1)}}
	for mask := 0; mask < 4; mask++ {
		for _, points := range []int64{0, 1000} {
			n := model.NightScore{PlayerID: "p"}
			for i, f := range fights {
				u := model.Part{Name: "utility", NotBuilt: true}
				if mask&(1<<i) != 0 {
					u = model.Part{Name: "utility", Tenths: model.Some(points), Coverage: 100}
				}
				row := model.FightScore{PlayerID: "p", FightID: f.ID, Role: "healer", Parts: []model.Part{{Name: "output", Tenths: model.Some(800), Coverage: 100}, u}}
				if slices.Contains(row.ExcludedParts(), "utility") != u.NotBuilt {
					t.Fatal("fight metadata")
				}
				n.Fights = append(n.Fights, row)
			}
			sum, err := score.NightRoleParts(model.RunRaid, fights, n, c)
			if err != nil {
				t.Fatal(err)
			}
			table, why := pipeline.NightParts(sum, c)
			if why != "" || len(table) < 4 || (sum.Parts["utility"] != nil) != (mask != 0) {
				t.Fatalf("mask=%d: %v %s", mask, sum, why)
			}
			if mask != 0 && (table[3].Score != pipeline.Decimal(sum.Parts["utility"]) || table[3].Weight != "18%") {
				t.Fatalf("measured Utility: %+v", table[3])
			}
			if got := n.ExcludedParts(); !slices.Equal(got, sum.ExcludedParts) || slices.Contains(got, "utility") != (mask == 0) {
				t.Errorf("mask=%d: excluded=%v, row=%+v", mask, got, table[3])
			}
		}
	}
}
