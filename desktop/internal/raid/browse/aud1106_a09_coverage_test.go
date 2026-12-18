package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

// The pack's player header must not contradict a measured pull.
func TestA09BrowseCoverage(t *testing.T) {
	row := object{}
	doc := object{"players": []any{row}}
	n := model.NightScore{PlayerID: "p", Fights: []model.FightScore{{Parts: []model.Part{{Name: "utility", NotBuilt: true}}}, {Parts: []model.Part{{Name: "utility", Tenths: model.Some(900)}}}}}
	if err := appendCoverageDetail(doc, []model.NightScore{n}, []model.Actor{{ID: "p"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := row["excludedParts"]; ok {
		t.Fatal(row)
	}
}
