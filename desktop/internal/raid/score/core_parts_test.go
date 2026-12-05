package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestNotBuiltCannotPublishMeasuredPart(t *testing.T) {
	for _, measured := range []bool{false, true} {
		p := model.Part{Name: "mechanics", NotBuilt: true, Coverage: 50, Evidence: model.Evidence{Text: "Measured.", Counts: map[string]int64{}}}
		if measured {
			p.Tenths = model.Some(700)
		}
		if err := score.ValidatePart(p); err == nil {
			t.Fatal("inconsistent not-built metadata accepted")
		}
	}
}

func rankReason(n model.NightScore) string {
	v := reflect.ValueOf(n).FieldByName("UnrankedReason")
	if !v.IsValid() {
		return ""
	}
	return v.String()
}
func roleWeights(c *cfg.Config, role string, w cfg.PartWeights) {
	switch role {
	case "dps":
		c.Scoring.Weights.DPS = w
	case "healer":
		c.Scoring.Weights.Healer = w
	case "tank":
		c.Scoring.Weights.Tank = w
	}
}
func TestCorePartsRequiredToRank(t *testing.T) {
	for _, role := range []string{"dps", "healer", "tank"} {
		t.Run(role, func(t *testing.T) {
			for _, core := range config(t).Scoring.CoreParts[role] {
				c := config(t)
				// All coverage is supplied by a non-core part, even with the core
				// disabled. A zero role weight never bypasses the core guard.
				roleWeights(&c, role, cfg.PartWeights{Activity: 100})
				f := fixture(role, role)
				if n := score.Score([]model.Fight{f}, nil, nil, c)[0]; !n.Rank.Present {
					t.Fatal("control did not rank")
				}
				delete(c.Scoring.MeasureWeights, core)
				if role == "healer" && core == "output" {
					c.Scoring.Healer.TeamShare, c.Scoring.Healer.IndividualShare = 0, 1
				}
				n := score.Score([]model.Fight{f}, nil, nil, c)[0]
				if n.Coverage != 100 || !n.Tenths.Present || n.Rank.Present || rankReason(n) != "core part not measured: "+core {
					t.Fatalf("coverage=%d rank=%v reason=%q", n.Coverage, n.Rank, rankReason(n))
				}
				if part(t, n, core).NotBuilt {
					t.Fatal("a core part cannot be not built")
				}
			}
		})
	}
}
func TestCorePartsConfigControlsRanking(t *testing.T) {
	c := config(t)
	f := fixture("healer", "healer")
	c.Scoring.Weights.Healer = cfg.PartWeights{Output: 100}
	c.Scoring.Healer.TeamShare, c.Scoring.Healer.IndividualShare = 1, 0
	c.Scoring.GCDMs = nil
	n := score.Score([]model.Fight{f}, nil, nil, c)[0]
	if !n.Rank.Present {
		t.Fatal("healing output alone should rank")
	}
	c.Scoring.CoreParts["healer"] = []string{"output", "activity"}
	n = score.Score([]model.Fight{f}, nil, nil, c)[0]
	if n.Rank.Present || rankReason(n) != "core part not measured: activity" {
		t.Fatal("rank did not follow configured core list")
	}
	// Even an unbuilt core remains in the denominator and blocks ranking.
	c.Scoring.CoreParts["healer"] = []string{"utility"}
	n = score.Score([]model.Fight{f}, nil, nil, c)[0]
	if part(t, n, "utility").NotBuilt || n.Rank.Present || rankReason(n) != "core part not measured: utility" {
		t.Fatal("core utility was silently excluded")
	}
}
func TestCoreWithoutActivityOrPeerPartsRanks(t *testing.T) {
	for _, role := range []string{"dps", "healer", "tank"} {
		t.Run(role, func(t *testing.T) {
			c := config(t)
			f := fixture(role, role)
			c.Scoring.GCDMs = nil
			// Keep a positive weight for missing activity: treating absence as
			// a zero score (or as a required part) must fail this regression.
			roleWeights(&c, role, cfg.PartWeights{Output: 70, Activity: 30})
			wantCoverage := 70
			if role == "healer" {
				f = fixture(role) // no peer-based output half or activity
				c.Scoring.Healer.TeamShare, c.Scoring.Healer.IndividualShare = 1, 0
			}
			if role == "tank" {
				roleWeights(&c, role, cfg.PartWeights{Mechanics: 70, Output: 20, Activity: 10})
				wantCoverage = 87 // the unbuilt optional output leaves the total
				c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 100}
				delete(c.Scoring.MeasureWeights, "output")
			}
			n := score.Score([]model.Fight{f}, nil, nil, c)[0]
			if !n.Rank.Present || n.Coverage != wantCoverage || part(t, n, "activity").Tenths.Present {
				t.Fatalf("core-only score=%v coverage=%d rank=%v", n.Tenths, n.Coverage, n.Rank)
			}
			core := c.Scoring.CoreParts[role][0]
			if n.Tenths != part(t, n, core).Tenths {
				t.Fatal("absent parts affected the score")
			}
		})
	}
}
func TestCoreGuardClearsEarlierRank(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Activity: 100}
	first, second := fixture("dps", "dps"), fixture("dps", "dps")
	first.ID, second.ID = "core-present", "core-absent"
	second.Events = nil
	for _, p := range second.Players {
		second.Events = append(second.Events, model.Event{TimeMs: 110000, Kind: model.CastSuccess, Src: p})
	}
	night := score.NewNight([]model.Fight{first, second}, nil, c)
	night.Fight(first, nil)
	if !night.Result()[0].Rank.Present {
		t.Fatal("initial core-measured fight did not rank")
	}
	night.Fight(second, nil)
	n := night.Result()[0]
	if n.Coverage != 100 || !n.Tenths.Present || n.Rank.Present || n.UnrankedReason != "core part not measured: output" {
		t.Fatal("later missing core retained an earlier rank")
	}
}

func TestLoneTankReasonEvenAboveCoverageCut(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.Tank = cfg.PartWeights{Mechanics: 100}
	c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 100}
	n := score.Score([]model.Fight{fixture("tank")}, nil, nil, c)[0]
	if n.Coverage != 100 || !n.Tenths.Present || n.Rank.Present || rankReason(n) != "no second tank to compare with" {
		t.Fatalf("coverage=%d rank=%v reason=%q", n.Coverage, n.Rank, rankReason(n))
	}
}
