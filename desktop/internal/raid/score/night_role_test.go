package score_test

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestMajorityNightRole(t *testing.T) {
	for _, tc := range []struct {
		name      string
		boss, all map[string]int
		role      string
		varies    bool
	}{
		{"boss-first", map[string]int{"dps": 2, "tank": 1}, map[string]int{"dps": 2, "tank": 9}, "dps", false},
		{"boss-tie-total", map[string]int{"dps": 1, "healer": 1}, map[string]int{"dps": 2, "healer": 1, "tank": 8}, "dps", false},
		{"complete-tie", map[string]int{"dps": 1, "healer": 1}, map[string]int{"dps": 2, "healer": 2}, "", true},
		{"no-boss", nil, map[string]int{"dps": 2, "tank": 1}, "dps", false},
		{"no-boss-tie", nil, map[string]int{"dps": 1, "tank": 1}, "", true},
		{"three-way", map[string]int{"dps": 1, "healer": 1, "tank": 1}, map[string]int{"dps": 2, "healer": 2, "tank": 3}, "tank", false},
		{"no-data", nil, nil, "", false},
		{"unknown", nil, map[string]int{"": 5, "unknown": 4}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role, varies := score.MajorityNightRole(tc.boss, tc.all)
			if role != tc.role || varies != tc.varies {
				t.Fatalf("role=%q varies=%v", role, varies)
			}
		})
	}
}

func TestNightRoleRankingAndTies(t *testing.T) {
	for _, tc := range []struct {
		name          string
		bosses, pulls []string
		role, reason  string
	}{
		{"boss-majority", []string{"dps", "dps", "tank"}, []string{"tank", "tank", "tank"}, "dps", ""},
		{"boss-tie-total-break", []string{"dps", "healer"}, []string{"dps"}, "dps", ""},
		{"boss-tie-no-break", []string{"dps", "healer"}, []string{"dps", "healer"}, "", "role varies"},
		{"night-lone-tank", []string{"tank", "tank", "dps"}, []string{"dps"}, "tank", "no second tank to compare with"},
		{"off-role-missing-core", []string{"dps", "dps"}, []string{"healer"}, "dps", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config(t)
			c.Scoring.Weights.DPS = cfg.PartWeights{Output: 100}
			c.Scoring.Weights.Healer = cfg.PartWeights{Output: 100}
			c.Scoring.Weights.Tank = cfg.PartWeights{Mechanics: 100}
			c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 100}
			c.Scoring.Healer.TeamShare, c.Scoring.Healer.IndividualShare = 1, 0
			if tc.name == "off-role-missing-core" {
				c.Scoring.CoreParts["healer"] = []string{"utility"}
			}
			var fights, selected []model.Fight
			for i, role := range append(append([]string{}, tc.bosses...), tc.pulls...) {
				f := fixture(role, "dps")
				f.ID, f.Boss = fmt.Sprintf("role-fight-%d", i), i < len(tc.bosses)
				// Count fights, not kill/wipe or low-confidence score weights.
				if role == "dps" {
					f.Success = model.Some(0)
					f.DurationMs = model.Some(30000)
				}
				fights = append(fights, f)
				// 1.9.11 R1: a boss pull he tanked also counts in a night
				// role other than tank, and (1.10.4) a boss pull he healed in
				// one other than healer; any other off-role pull does not.
				if role == tc.role || tc.role != "" && f.Boss && (tc.role != "tank" && role == "tank" || tc.role != "healer" && role == "healer") {
					selected = append(selected, f)
				}
			}
			actor := fights[0].Players[0]
			n := playerScore(t, score.Score(fights, nil, nil, c), actor)
			if n.Rank.Present != (tc.reason == "") || n.UnrankedReason != tc.reason {
				t.Fatalf("rank=%v reason=%q", n.Rank, n.UnrankedReason)
			}
			if tc.role != "" {
				want := playerScore(t, score.Score(selected, nil, nil, c), actor)
				if n.Tenths != want.Tenths || n.Coverage != want.Coverage {
					t.Fatal("off-role scores diluted night")
				}
			}
			// The streaming path receives role-less metadata, then the original fights.
			metadata := append([]model.Fight{}, fights...)
			for i := range metadata {
				metadata[i].Roles = nil
				metadata[i].Events = nil
			}
			stream := score.NewNight(model.RunRaid, metadata, nil, c)
			for _, f := range fights {
				stream.Fight(f, nil)
				stream.Result()
			}
			if !reflect.DeepEqual(stream.Result(), score.Score(fights, nil, nil, c)) {
				t.Fatal("streaming role majority diverged")
			}
		})
	}
}

func TestNightRoleIgnoresLoneTankTrash(t *testing.T) {
	c := config(t)
	boss, pull := fixture("dps", "dps"), fixture("tank", "dps")
	boss.ID, pull.ID, pull.Boss = "boss", "pull", false
	want := playerScore(t, score.Score([]model.Fight{boss}, nil, nil, c), boss.Players[0])
	if !want.Rank.Present {
		t.Fatal("DPS control must rank")
	}
	for _, fights := range [][]model.Fight{{boss, pull}, {pull, boss}} {
		n := playerScore(t, score.Score(fights, nil, nil, c), boss.Players[0])
		if !n.Rank.Present || n.UnrankedReason != "" || n.Tenths != want.Tenths || n.Coverage != want.Coverage {
			t.Fatalf("off-role pull affected night: score=%v coverage=%d rank=%v reason=%q", n.Tenths, n.Coverage, n.Rank, n.UnrankedReason)
		}
		if len(n.Fights) != 2 {
			t.Fatal("off-role per-fight evidence was removed")
		}
		found := false
		for _, f := range n.Fights {
			if f.FightID == pull.ID {
				// The pull is a tank row; the lone-tank guard is a night judgement.
				found = f.Role == "tank" && f.UnrankedReason == ""
			}
		}
		if !found {
			t.Fatal("synthetic pull did not reproduce the tank row, or carried a night reason")
		}
	}
}
