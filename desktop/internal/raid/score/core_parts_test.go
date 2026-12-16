package score_test

import (
	"fmt"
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
				// The core is unmeasured in every fight: the night keeps the score
				// of its measured parts and is unranked with the core reason.
				if n.Fights[0].Coverage != 100 || !n.Fights[0].Tenths.Present || n.Fights[0].UnrankedReason != "core part not measured: "+core || n.Coverage != 100 || n.Tenths != n.Fights[0].Tenths || n.Rank.Present || rankReason(n) != "core part not measured: "+core {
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
				wantCoverage = 100 // no other healer: activity leaves the total (1.9.11 C2)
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

// coreless copies f with only casts, so output (the DPS core) is unmeasured.
func coreless(f model.Fight, id string) model.Fight {
	f.ID, f.Events = id, nil
	for _, p := range f.Players {
		f.Events = append(f.Events, model.Event{TimeMs: 110000, Kind: model.CastSuccess, Src: p})
	}
	return f
}

// The core guard is judged over the night. A core-less trash pull alone is
// below the provisional cut, so the night has no score and the generic reason
// comes first; a later fight that measures the core makes the night rank.
func TestCoreGuardIsJudgedOverTheNight(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Activity: 100}
	boss := fixture("dps", "dps")
	pull := coreless(boss, "core-absent-pull")
	pull.Boss = false
	night := score.NewNight(model.RunRaid, []model.Fight{pull, boss}, nil, c)
	night.Fight(pull, nil)
	n := night.Result()[0]
	if n.Rank.Present || n.Tenths.Present || n.UnrankedReason != "not enough measured data" {
		t.Fatalf("core-less night: score=%v rank=%v reason=%q", n.Tenths, n.Rank, n.UnrankedReason)
	}
	night.Fight(boss, nil)
	n = night.Result()[0]
	// 95% boss share measured; the pull keeps its 5% weight with no coverage.
	if !n.Rank.Present || n.UnrankedReason != "" || n.Coverage != 95 {
		t.Fatalf("later core-measured fight: coverage=%d rank=%v reason=%q", n.Coverage, n.Rank, n.UnrankedReason)
	}
}

// Ruling: a core part missing in ONE fight only removes that fight's
// contribution; the night ranks when the core is measured elsewhere.
func TestCoreMissingInOneFightOnlyDropsThatFight(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Output: 50, Activity: 50}
	var measured []model.Fight
	for i := 0; i < 4; i++ {
		f := fixture("dps", "dps")
		f.ID = fmt.Sprintf("boss-%d", i)
		measured = append(measured, f)
	}
	want := score.Score(measured, nil, nil, c)[0]
	if !want.Rank.Present || want.Coverage != 100 {
		t.Fatalf("control: coverage=%d rank=%v", want.Coverage, want.Rank)
	}
	missing := coreless(measured[0], "boss-coreless")
	for _, fights := range [][]model.Fight{append(append([]model.Fight{}, measured...), missing), append([]model.Fight{missing}, measured...)} {
		n := score.Score(fights, nil, nil, c)[0]
		var row model.FightScore
		for _, fs := range n.Fights {
			if fs.FightID == missing.ID {
				row = fs
			}
		}
		// The core-less fight still scores its activity as evidence, but adds
		// no points: the night score equals the four measured fights' score.
		if !row.Tenths.Present || row.UnrankedReason != "core part not measured: output" {
			t.Fatalf("core-less row: score=%v reason=%q", row.Tenths, row.UnrankedReason)
		}
		if !n.Rank.Present || n.UnrankedReason != "" || n.Tenths != want.Tenths || n.Coverage != 80 {
			t.Fatalf("one core-less fight: score=%v/%v coverage=%d rank=%v reason=%q", n.Tenths, want.Tenths, n.Coverage, n.Rank, n.UnrankedReason)
		}
	}
	// Control: the core unmeasured in every fight keeps the existing reason.
	var none []model.Fight
	for i, f := range measured {
		none = append(none, coreless(f, fmt.Sprintf("none-%d", i)))
	}
	n := score.Score(none, nil, nil, c)[0]
	if n.Rank.Present || n.UnrankedReason != "core part not measured: output" {
		t.Fatalf("core never measured: rank=%v reason=%q", n.Rank, n.UnrankedReason)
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

// The per-fight core check reads the configured list: with DPS core set to
// activity, a fight missing only output still counts toward the night.
func TestFightCoreFollowsConfiguredList(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Output: 50, Activity: 50}
	c.Scoring.CoreParts["dps"] = []string{"activity"}
	var fights []model.Fight
	for i := 0; i < 4; i++ {
		f := fixture("dps", "dps")
		f.ID = fmt.Sprintf("boss-%d", i)
		fights = append(fights, f)
	}
	fights = append(fights, coreless(fights[0], "boss-no-output"))
	n := score.Score(fights, nil, nil, c)[0]
	// (4 x 100 + 50) / 5: the output-less fight keeps its activity half.
	if !n.Rank.Present || n.Coverage != 90 || n.UnrankedReason != "" {
		t.Fatalf("coverage=%d rank=%v reason=%q", n.Coverage, n.Rank, n.UnrankedReason)
	}
}
