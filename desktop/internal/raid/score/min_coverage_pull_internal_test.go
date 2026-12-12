package score

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Other-logs audit: a 1.21 s progress wipe weighed as a kill in the night's
// coverage and unranked a player (rank 9, coverage 68% -> 58%). A pull under
// scoring.confidence.min_coverage_pull_ms (10 s) gets zero coverage weight;
// its score weight is unchanged.
func TestPullUnderMinCoverageLengthHasNoCoverageWeight(t *testing.T) {
	cp, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	c := *cp
	if c.Scoring.Confidence.MinCoveragePullMs != 10000 {
		t.Fatalf("min_coverage_pull_ms %d, want 10000", c.Scoring.Confidence.MinCoveragePullMs)
	}
	fs := model.FightScore{Parts: []model.Part{{Name: "output", Tenths: model.Some(800)}}}
	for _, tc := range []struct {
		ms   int64
		want int64
	}{{1210, 0}, {9999, 0}, {10000, 1}, {60000, 1}} {
		var n nightTotals
		f := model.Fight{ID: "w", Boss: true, Success: model.Some(0), DurationMs: model.Some(tc.ms)}
		n.include(f, fs, integer(50), false, c)
		if n.covBoss.weight.Cmp(integer(tc.want)) != 0 || n.boss.weight.Cmp(integer(1)) != 0 {
			t.Errorf("%d ms: coverage weight %s, score weight %s", tc.ms, n.covBoss.weight.RatString(), n.boss.weight.RatString())
		}
	}
}
