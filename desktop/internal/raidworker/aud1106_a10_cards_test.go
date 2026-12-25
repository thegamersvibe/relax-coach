package raidworker

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Synthetic result boundary: each role has the same single measured
// preparation gap. No log, roster or expected number from a real night.
func TestRaidCardGoldens(t *testing.T) {
	c := rules(t)
	for _, role := range []string{"dps", "healer", "tank"} {
		t.Run(role, func(t *testing.T) {
			a := model.Actor{ID: "Player-999-AABBCC01", Name: "Invented" + role + "-Example"}
			f := model.Fight{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(role))), Boss: true, Name: "Training Tower", EncounterID: 42, StartMs: 1000, EndMs: 61000, DurationMs: model.Some(60000), Success: model.Some(1), Players: []model.Actor{a}, Roles: map[string]string{a.ID: role}}
			fs := model.FightScore{FightID: f.ID, Role: role, PlayerID: a.ID, Tenths: model.Some(950), Coverage: 100}
			for _, k := range result.BreakdownParts() {
				if k == "mana" && role != "healer" {
					continue
				}
				p := model.Part{Name: k, Tenths: model.Some(1000), Coverage: 100, Evidence: model.Evidence{Text: "Measured", Counts: map[string]int64{}}}
				if k == "output" || k == "activity" {
					p.Baseline = "role"
				}
				if k == "preparation" {
					p.Tenths = model.Some(500)
					p.Evidence.Counts = map[string]int64{"enchant_missing.back": 1}
				}
				fs.Parts = append(fs.Parts, p)
			}
			n := model.NightScore{PlayerID: a.ID, Fights: []model.FightScore{fs}, Tenths: fs.Tenths, Coverage: fs.Coverage}
			in := result.Input{Kind: model.RunRaid, ConfigVersion: c.ConfigVersion(), Roster: f.Players, Fights: []model.Fight{f}, Scores: []model.NightScore{n}, IncludeBreakdown: true, IncludeMana: true}
			run := fights.Run{Kind: in.Kind, Roster: in.Roster, Fights: in.Fights}
			var err error
			in.Explain, in.Breakdowns, err = pipeline.NightExplanations(run, in.Scores, nil, pipeline.AvoidTally{}, nil, c, true, func(_ string, m score.Mistake) model.Opt {
				if m.Prep {
					return model.Some(50) // stated: the rows are invented, there is no fight to score
				}
				return model.Some(0)
			})
			if err != nil {
				t.Fatal(err)
			}
			file, err := result.Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			var root struct {
				Players map[string]struct{ Explain, Breakdown json.RawMessage }
			}
			if err := json.Unmarshal(file.Bytes, &root); err != nil {
				t.Fatal(err)
			}
			row := root.Players[a.Name]
			got := string(row.Explain) + "\n" + string(row.Breakdown) + "\n"
			if !strings.Contains(got, "enchant back") || strings.Contains(got, "Invented") {
				t.Fatal(got)
			}
			for _, b := range cardOneBasis(row.Explain) {
				t.Errorf("%s card, one basis (COMPILED D20): %s", role, b)
			}
			want, err := os.ReadFile("testdata/aud1106_a10_" + role + ".golden")
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != got {
				t.Errorf("%s card changed: %s", role, got)
			}
		})
	}
}
