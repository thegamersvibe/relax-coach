package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.8.0 (E3 ruling): a boss pull shorter than
// scoring.night.min_coverage_pull_ms carries no coverage weight, so a
// 1.21 s progress wipe the player was not measured in cannot unrank him.
// A pull of exactly min_coverage_pull_ms counts; 0 switches the rule off.

// e3ShortWipe is a progress wipe of ms milliseconds in which the first
// player has no own events, so he is not measured there.
func e3ShortWipe(dt int64, id string, ms int64) model.Fight {
	f := e3Wipe(dt, id)
	f.DurationMs = model.Some(ms)
	events := f.Events[:0:0]
	for _, e := range f.Events {
		if e.Src.ID != f.Players[0].ID {
			events = append(events, e)
		}
	}
	f.Events = events
	return f
}

func TestE3MinCoveragePullShipped(t *testing.T) {
	if n := config(t).Scoring.Night; n.MinCoveragePullMs != 10000 {
		t.Fatalf("shipped min_coverage_pull_ms %d, want 10000", n.MinCoveragePullMs)
	}
}

func TestE3ShortPullCarriesNoCoverageWeight(t *testing.T) {
	c := config(t)
	k := e3Kill(0, "b")
	base := e3Night(t, c, k).Coverage
	if base == 0 {
		t.Fatal("fixture kill has no coverage")
	}
	if got := e3Night(t, c, k, e3ShortWipe(200000, "a", 1210)).Coverage; got != base {
		t.Fatalf("a 1.21 s pull moved coverage %d -> %d", base, got)
	}
	if got := e3Night(t, c, k, e3ShortWipe(200000, "a", 9999)).Coverage; got != base {
		t.Fatalf("a 9.999 s pull moved coverage %d -> %d", base, got)
	}
	// Exactly min_coverage_pull_ms is not under it: the pull counts.
	if got := e3Night(t, c, k, e3ShortWipe(200000, "a", 10000)).Coverage; got >= base {
		t.Fatalf("a 10 s unmeasured pull kept coverage %d (base %d)", got, base)
	}
}

func TestE3ShortPullRuleOff(t *testing.T) {
	c := config(t)
	c.Scoring.Night.MinCoveragePullMs = 0
	k := e3Kill(0, "b")
	base := e3Night(t, c, k).Coverage
	if got := e3Night(t, c, k, e3ShortWipe(200000, "a", 1210)).Coverage; got >= base {
		t.Fatalf("rule off: a 1.21 s unmeasured pull kept coverage %d (base %d)", got, base)
	}
}

// A short pull the player was measured in keeps its score weight: the rule
// only takes it out of the coverage.
func TestE3ShortPullKeepsScoreWeight(t *testing.T) {
	c := config(t)
	k, w := e3Kill(0, "b"), e3Wipe(200000, "a")
	w.DurationMs = model.Some(1210)
	on := e3Night(t, c, k, w)
	c.Scoring.Night.MinCoveragePullMs = 0
	off := e3Night(t, c, k, w)
	if on.Tenths != off.Tenths {
		t.Fatalf("score moved %v -> %v", off.Tenths, on.Tenths)
	}
}
