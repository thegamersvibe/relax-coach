package score_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.12 off-tank coverage, review round 2: the paths the first tests left
// unpinned. Tests only; the rule and its numbers are those of c68a382b.

// healerOffTankNight is a raid night of boss kills (two tanks, two healers,
// three dps) where the first healer (player 2) heals the first own boss
// pulls, then plays dps flagged off-tank on the next off pulls, then heals one
// trash pull. The trash pull breaks the boss-count tie, so his night role is
// healer and his off-tank pulls reach it through the R2 merge.
func healerOffTankNight(t *testing.T, own, off int) []model.Fight {
	t.Helper()
	var fights []model.Fight
	for i := 0; i < own+off+1; i++ {
		f := at(fixture("tank", "tank", "healer", "healer", "dps", "dps", "dps"), int64(i)*200000, fmt.Sprintf("otcH%d", i), 1)
		id := f.Players[2].ID
		switch {
		case i >= own+off:
			f.Boss = false
		case i >= own:
			f.Roles[id] = "dps"
			markOffTank(t, &f, id)
		}
		fights = append(fights, f)
	}
	return fights
}

// A healer night with as many merged off-tank pulls as own boss pulls. The
// off-tank pulls count in the healer night (R2 merge) at their score weight
// and are neutral for its coverage; the night has its own boss pulls, so it
// is not an off-tank-only night and ranks. Night score and coverage are
// pinned at their c68a382b values: dropping the merge moves the score, and
// counting only the night role's own boss pulls in the merged totals makes
// the night read as off-tank-only (not enough measured data).
func TestOffTankCoverage_HealerNightMergesOffTankPulls(t *testing.T) {
	c := config(t)
	fights := healerOffTankNight(t, 2, 2)
	checkStream(t, model.RunRaid, fights, c)
	ns := playerScore(t, score.Score(fights, nil, nil, c), fights[0].Players[2])
	off, healer := 0, 0
	for _, fs := range ns.Fights {
		switch {
		case fs.Role == "dps" && slices.Contains(fs.Flags, offTankFlag):
			off++
		case fs.Role == "healer":
			healer++
		}
	}
	if off != 2 || healer != 3 {
		t.Fatalf("premise: %d off-tank rows and %d healer rows, want 2 and 3", off, healer)
	}
	if !ns.Rank.Present || ns.UnrankedReason != "" {
		t.Fatalf("healer night with merged off-tank pulls: rank %v reason %q, want ranked, no reason", ns.Rank, ns.UnrankedReason)
	}
	if ns.Coverage != wantHealerMergeCoverage || ns.Tenths != model.Some(wantHealerMergeTenths) {
		t.Fatalf("healer night coverage %d score %v, want %d and %d tenths (c68a382b)", ns.Coverage, ns.Tenths, wantHealerMergeCoverage, wantHealerMergeTenths)
	}
}

// The healer night at c68a382b: coverage 66 (the healer rows alone; the
// off-tank rows add no coverage weight) and score 91.4 (healer and off-tank
// rows together).
const (
	wantHealerMergeCoverage = 66
	wantHealerMergeTenths   = 914
)

// shortKill makes f a boss kill of ms milliseconds with every event inside
// it, so the pull is shorter than min_coverage_pull_ms and still engaged.
func shortKill(f *model.Fight, ms int64) {
	f.DurationMs = model.Some(ms)
	f.EndMs = f.StartMs + ms
	for i := range f.Events {
		f.Events[i].TimeMs = f.StartMs + ms/2
	}
}

// Off-tank boss pulls plus one ordinary boss pull shorter than
// min_coverage_pull_ms: the short pull is a boss pull he played as dps, so the
// night is not off-tank-only, even though no boss pull gives coverage. Today
// (c68a382b) the night keeps the low-coverage reason; a boss count that skips
// pulls without coverage weight would turn it into not enough measured data.
func TestOffTankCoverage_ShortOrdinaryBossKeepsCoverageReason(t *testing.T) {
	c := config(t)
	fights := offTankNight(t, 4, []int{0, 1, 2}, 0)
	shortKill(&fights[3], 5000)
	if ms := c.Scoring.Night.MinCoveragePullMs; ms <= 5000 {
		t.Fatalf("premise: min_coverage_pull_ms %d, want over 5000", ms)
	}
	ns := offTankDps(t, fights, c)
	if fs := ns.Fights[3]; fs.Role != "dps" || slices.Contains(fs.Flags, offTankFlag) || !fs.Tenths.Present {
		t.Fatalf("premise: short pull row %q %v score %v, want an unflagged, scored dps row", fs.Role, fs.Flags, fs.Tenths)
	}
	if !ns.Tenths.Present || ns.Rank.Present || ns.UnrankedReason != model.ReasonLowCoverage || ns.Coverage != 0 {
		t.Fatalf("off-tank bosses plus a short boss: score %v rank %v reason %q coverage %d, want a score, unranked, %q, coverage 0", ns.Tenths, ns.Rank, ns.UnrankedReason, ns.Coverage, model.ReasonLowCoverage)
	}
}
