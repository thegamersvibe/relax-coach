package score_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"testing"
)

func TestRaidRankingRequiresAdmittedBoss(t *testing.T) {
	c := config(t)
	// Make rank reachable for trash-only evidence so another coverage gate cannot
	// hide a missing admitted-boss gate. Production thresholds are unchanged.
	c.Scoring.Confidence.MinCoverage = .01
	c.Scoring.Confidence.ProvisionalMinCoverage = .01
	for _, mode := range []string{"trash-only", "unadmitted-boss", "admitted-boss"} {
		t.Run(mode, func(t *testing.T) {
			f := fixture("dps", "dps", "dps")
			f.Boss = false
			f.EncounterID = 0
			fs := []model.Fight{f}
			if mode != "trash-only" {
				b := fixture("dps", "dps", "dps")
				b.ID = "boss"
				if mode == "unadmitted-boss" {
					b.GroupSize = 5
				}
				fs = append(fs, b)
			}
			for _, n := range score.Score(fs, nil, nil, c) {
				if !n.Tenths.Present {
					t.Fatal("fixture did not reach numeric scoring")
				}
				if n.Rank.Present != (mode == "admitted-boss") {
					t.Errorf("rank present=%v want=%v", n.Rank.Present, mode == "admitted-boss")
				}
				want := 1
				if mode == "admitted-boss" {
					want = 2
				}
				if len(n.Fights) != want {
					t.Errorf("rows=%d want=%d", len(n.Fights), want)
				}
			}
		})
	}
}
