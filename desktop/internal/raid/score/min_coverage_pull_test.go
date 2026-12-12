package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Other-logs audit: a 1.21 s progress wipe weighed as a kill in the night's
// coverage and unranked a player (rank 9, coverage 68% -> 58%). A pull under
// scoring.confidence.min_coverage_pull_ms (10 s) gets zero coverage weight.
func TestPullUnderMinCoverageLengthHasNoCoverageWeight(t *testing.T) {
	c := config(t)
	if c.Scoring.Confidence.MinCoveragePullMs != 10000 {
		t.Fatalf("min_coverage_pull_ms %d, want 10000", c.Scoring.Confidence.MinCoveragePullMs)
	}
	var base []model.Fight
	for _, id := range []string{"k1", "k2"} {
		f := fixture("tank", "dps", "dps", "dps")
		f.ID = id
		base = append(base, f)
	}
	short := fixture("tank", "dps", "dps", "dps")
	short.ID, short.EncounterID, short.Success, short.DurationMs = "w-short", base[0].EncounterID+1, model.Some(0), model.Some(1210)
	short.Events = nil // nothing measured in 1.21 s
	without := playerScore(t, score.Score(base, nil, nil, c), base[0].Players[1])
	with := playerScore(t, score.Score(append(append([]model.Fight(nil), base...), short), nil, nil, c), base[0].Players[1])
	if with.Coverage != without.Coverage {
		t.Fatalf("coverage %d with the 1.21 s wipe, %d without", with.Coverage, without.Coverage)
	}
}
