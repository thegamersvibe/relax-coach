package score_test

import (
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The same on/off scorer rows go through the app table and result.Encode.
func TestA09UtilityPublication(t *testing.T) {
	c := manaConfig(t)
	_, a, b, d := manaFight()
	f := dispelPull("first", 9, 4, a)
	f.Events = append(f.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
	g, _, _, _ := manaFight()
	g.ID = "second"
	g.Events = append(g.Events, mt.At(102000).Src(b).Dst(d).Heal(5000, 0).Build(), manaAt(120000, a, 1))
	fights := []model.Fight{f, g}
	var previous model.NightScore
	for _, on := range []bool{false, true} {
		rules := c
		if !on {
			rules = utilityFullyOff(c)
		}
		scores := score.Score(fights, nil, nil, rules)
		n := playerScore(t, scores, a)
		sum, err := score.NightRoleParts(model.RunRaid, fights, n, rules)
		if err != nil {
			t.Fatal(err)
		}
		parts, _ := pipeline.NightParts(sum, rules)
		if (parts[3].Weight == "excluded") == on {
			t.Fatalf("on=%t row=%v", on, parts[3])
		}
		if on && (n.Tenths.V <= previous.Tenths.V || n.Coverage != previous.Coverage || n.Rank.Present != previous.Rank.Present) {
			t.Fatalf("on %v off %v", n.Tenths, previous.Tenths)
		}
		previous = n
		file, err := result.Encode(result.Input{Kind: model.RunRaid, InstanceID: model.Some(f.InstanceID), ConfigVersion: "1.10.5", Roster: f.Players, Fights: fights, Scores: scores, IncludeCoverageDetail: true})
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Players map[string]struct {
				ExcludedParts []string
				Night         struct {
					Rank            int64
					Score, Coverage float64
				}
			}
		}
		if err := json.Unmarshal(file.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		p := doc.Players[a.Name]
		if p.Night.Score != float64(n.Tenths.V)/10 || p.Night.Coverage != float64(n.Coverage)/100 || p.Night.Rank != n.Rank.V || (len(p.ExcludedParts) > 0) == on {
			t.Fatalf("on=%t encoded=%+v", on, p)
		}
	}
}
