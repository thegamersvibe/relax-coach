package pipeline

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA09MissingPartWords(t *testing.T) {
	c := testConfig(t)
	for _, tc := range []struct {
		role, reason, want string
		off                bool
	}{
		{"dps", "", "not measured", false}, {"tank", "", "not measured", false}, // COMPILED D30b
		{"healer", "", "not measured", false}, {"healer", "lowered", "not counted", false}, {"healer", "", "off", true},
	} {
		c.Scoring.Healer.UtilityOff = nil
		if tc.off {
			c.Scoring.Healer.UtilityOff = []string{"dispels", "mana", "battle_rez"}
		}
		u := model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: map[string]int64{}}}
		if tc.reason == "lowered" {
			u.Evidence.Counts["utility_not_counted.lowered"] = 1
		}
		row := model.NightScore{Fights: []model.FightScore{{FightID: "k", Role: tc.role, Parts: []model.Part{u}}}}
		sum, err := score.NightRoleParts(model.RunRaid, []model.Fight{{ID: "k", Boss: true, Success: model.Some(1)}}, row, c)
		if err != nil {
			t.Fatal(err)
		}
		parts, _ := NightParts(sum, c)
		if parts[3].Score != tc.want || parts[3].Weight != "excluded" {
			t.Errorf("%+v: %+v", tc, parts[3])
		}
	}
}

// A configured zero carries no weight; leaving it on cannot enable Utility.
func TestA09DisabledWeightedSignals(t *testing.T) {
	c := testConfig(t)
	c.Scoring.Healer.UtilityWeights = map[string]float64{"dispels": 100, "mana": 0}
	c.Scoring.Healer.UtilityOff = []string{"dispels"}
	summary := score.NightSummary{Role: "healer", ExcludedParts: []string{"utility"}}
	parts, _ := NightParts(summary, c)
	if parts[3].Score != "off" {
		t.Fatalf("all positive weights disabled, got %+v", parts[3])
	}
}

func TestA09RankStatusAndDecimal(t *testing.T) {
	n := model.NightScore{UnrankedReason: model.CorePartReason("output"), MetadataSkipped: map[string]bool{"wipe": true}, Fights: []model.FightScore{
		{FightID: "kill", Parts: []model.Part{{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear}}}},
		{FightID: "wipe", Parts: []model.Part{{Name: "output", Evidence: model.Evidence{Text: "Other"}}}},
	}}
	if a, b := RankStatus(n, model.RunRaid); a != "" || b != model.NoRankFormUnclear {
		t.Fatal(a, b)
	}
	if got := Decimal(big.NewRat(1701, 20)); got != "85.1" || Tenths(model.Some(851), "absent") != got {
		t.Fatal(got)
	}
}
