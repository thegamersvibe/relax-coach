package score_test

import (
	"math/big"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A part not built in one fight of the elected role must not hide the value
// another fight measured: the table shows that value. A part not built in every
// fight stays excluded.
func TestNightTableExclusionKeepsMeasuredValue(t *testing.T) {
	c := config(t)
	fights := []model.Fight{{ID: "boss-built", Boss: true}, {ID: "boss-unbuilt", Boss: true}}
	measured := func(name string, tenths int64) model.Part {
		return model.Part{Name: name, Tenths: model.Some(tenths), Coverage: 100}
	}
	unbuilt := func(name string) model.Part { return model.Part{Name: name, NotBuilt: true} }
	night := model.NightScore{PlayerID: "p", Fights: []model.FightScore{
		{FightID: "boss-built", PlayerID: "p", Role: "dps", Tenths: model.Some(700), Parts: []model.Part{measured("output", 800), measured("activity", 600), unbuilt("utility")}},
		{FightID: "boss-unbuilt", PlayerID: "p", Role: "dps", Tenths: model.Some(700), Parts: []model.Part{measured("output", 700), unbuilt("activity"), unbuilt("utility")}},
	}}
	got, err := score.NightRoleParts(model.RunRaid, fights, night, c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.ExcludedParts, []string{"utility"}) {
		t.Fatalf("excluded parts %v, want only the part built in no fight", got.ExcludedParts)
	}
	if got.Parts["activity"] == nil || got.Parts["activity"].Cmp(big.NewRat(60, 1)) != 0 {
		t.Fatalf("activity %v, want the measured fight's 60", got.Parts["activity"])
	}
	if got.Parts["output"] == nil || got.Parts["output"].Cmp(big.NewRat(75, 1)) != 0 {
		t.Fatalf("output %v, want 75", got.Parts["output"])
	}
}
