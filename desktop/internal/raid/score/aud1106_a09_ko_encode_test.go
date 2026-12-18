package score_test

import (
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"slices"
	"testing"
)

func TestA09KOEncodeHook(t *testing.T) {
	c := killsOnlyConfig(t)
	_, a, b, d := manaFight()
	wipe := dispelPull("wipe", 9, 4, a)
	wipe.Success = model.Some(0)
	wipe.Events = append(wipe.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
	kill, _, _, _ := manaFight()
	kill.Success = model.Some(1)
	kill.ID = "kill"
	kill.Events = append(kill.Events, mt.At(102000).Src(b).Dst(d).Heal(5000, 0).Build(), manaAt(120000, a, 1))
	var base model.NightScore
	for i, fights := range [][]model.Fight{{kill}, {wipe, kill}, {kill, wipe}} {
		scores := score.Score(fights, nil, nil, c)
		n := playerScore(t, scores, a)
		if i == 0 {
			base = n
		}
		if n.Tenths != base.Tenths || n.Rank != base.Rank || n.Coverage != base.Coverage || n.UnrankedReason != base.UnrankedReason {
			t.Fatal("numeric drift")
		}
		sum, err := score.NightRoleParts(model.RunRaid, fights, n, c)
		if err != nil {
			t.Fatal(err)
		}
		rows, _ := pipeline.NightParts(sum, c)
		if i != 0 {
			found := false
			for _, fs := range n.Fights {
				if fs.FightID == wipe.ID {
					for _, part := range fs.Parts {
						if part.Name == "utility" && part.Tenths.Present {
							found = true
						}
					}
				}
			}
			if !found {
				t.Fatal("fixture missing measured wipe")
			}
		}
		f, err := result.Encode(result.Input{Kind: model.RunRaid, InstanceID: model.Some(kill.InstanceID), ConfigVersion: "1.10.5", Roster: kill.Players, Fights: fights, Scores: scores, IncludeCoverageDetail: true})
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Players map[string]struct {
				ExcludedParts []string
				Fights        map[string]json.RawMessage
			}
		}
		if err := json.Unmarshal(f.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		p := doc.Players[a.Name]
		t.Log(i, n.ExcludedParts(), rows[3], p.ExcludedParts, len(p.Fights))
		if !slices.Contains(p.ExcludedParts, "utility") || !slices.Equal(p.ExcludedParts, sum.ExcludedParts) || !slices.Equal(n.ExcludedParts(), base.ExcludedParts()) || len(p.Fights) != len(fights) {
			t.Errorf("published exclusion or detail disagrees in case %d", i)
		}
	}
}
