package pipeline

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// COMPILED D30b (AST1106S Q2): the desktop page never uses the internal word
// "not built". A part left out because it would have lowered the score reads
// "not counted"; a part with no data reads "not measured".
func TestD30bPageStateWords(t *testing.T) {
	c := testConfig(t)
	for _, tc := range []struct {
		role, reason, want string
	}{
		{"dps", "", "not measured"}, {"tank", "", "not measured"},
		{"dps", "lowered", "not counted"}, {"tank", "lowered", "not counted"},
		{"healer", "", "not measured"}, {"healer", "lowered", "not counted"},
	} {
		u := model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: map[string]int64{}}}
		if tc.reason == "lowered" {
			u.Evidence.Counts["utility_not_counted.lowered"] = 1
		}
		fights := []model.Fight{{ID: "k", Boss: true, Success: model.Some(1)}}
		row := model.NightScore{Fights: []model.FightScore{{FightID: "k", Role: tc.role, Parts: []model.Part{u}}}}
		sum, err := score.NightRoleParts(model.RunRaid, fights, row, c)
		if err != nil {
			t.Fatal(err)
		}
		rows, _ := NightParts(sum, c)
		for _, r := range rows {
			if r.Name == "Utility" && r.Score != tc.want {
				t.Errorf("%s %s: night table %q, want %q", tc.role, tc.reason, r.Score, tc.want)
			}
		}
		views, _ := PlayerEvidence(row, fights, c)
		for _, v := range views {
			for _, p := range v.Parts {
				if p.Name == "utility" && (p.Score != tc.want || p.Weight != "excluded") {
					t.Errorf("%s %s: fight table %q/%q, want %q/excluded", tc.role, tc.reason, p.Score, p.Weight, tc.want)
				}
			}
		}
	}
}
