package score_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.12 off-tank coverage: an off-tank pull (1.9.11 R2, a dps flagged
// offTank on a raid boss pull) carries no coverage weight. It builds no output
// or activity, and utility (no configured measures) leaves the denominator, so
// with the shipped weights and no prep report only mechanics can cover it: 14
// of 27.5 = 50.9% in these fixtures (mechanics 20 plus the 7.5 of preparation
// left in the denominator), at most 20/27.5 = 72.7% with every mechanics
// measure covered. Counting it in the night coverage pushed a dps assigned to
// off-tank under the 0.60 ranking minimum. The pull is neutral: it leaves the
// coverage denominator and keeps its score weight (like a boss pull under
// min_coverage_pull_ms). A
// night whose boss pulls were all off-tanked has no boss coverage to judge: it
// is unranked as not enough measured data, never as coverage below the
// ranking minimum.

// offTankNight is a raid night of boss kills with two tanks and three dps;
// the first dps (player 2) is flagged off-tank on the pulls listed in off.
// trash adds that many trash pulls (the same roster, no flag) after them.
func offTankNight(t *testing.T, bosses int, off []int, trash int) []model.Fight {
	t.Helper()
	var fights []model.Fight
	for i := 0; i < bosses+trash; i++ {
		f := at(fixture("tank", "tank", "dps", "dps", "dps"), int64(i)*200000, fmt.Sprintf("otc%d", i), 1)
		if i >= bosses {
			f.Boss = false
		}
		if slices.Contains(off, i) {
			markOffTank(t, &f, f.Players[2].ID)
		}
		fights = append(fights, f)
	}
	return fights
}

func offTankDps(t *testing.T, fights []model.Fight, c cfg.Config) model.NightScore {
	t.Helper()
	checkStream(t, model.RunRaid, fights, c)
	return playerScore(t, score.Score(fights, nil, nil, c), fights[0].Players[2])
}

// The red case: a dps who off-tanked three of four bosses. Before the rule his
// night coverage is (84.57+3*50.91)/4 = 59.32 (shown as 59) and he is unranked
// for low coverage; with the rule it is the one boss he played as dps (84) and
// he ranks. His night score is unchanged: the off-tank pulls keep their score
// weight.
func TestOffTankCoverage_DpsNotPushedUnderMinimum(t *testing.T) {
	c := config(t)
	fights := offTankNight(t, 4, []int{1, 2, 3}, 0)
	ns := offTankDps(t, fights, c)
	off := 0
	for _, fs := range ns.Fights {
		if slices.Contains(fs.Flags, offTankFlag) {
			off++
			if fs.Coverage != 50 {
				t.Fatalf("premise: off-tank pull coverage %d, want 50", fs.Coverage)
			}
		} else if fs.Coverage != 84 {
			t.Fatalf("premise: dps pull coverage %d, want 84", fs.Coverage)
		}
	}
	if off != 3 {
		t.Fatalf("premise: %d off-tank rows, want 3", off)
	}
	if ns.Coverage != 84 || !ns.Rank.Present || ns.UnrankedReason != "" {
		t.Fatalf("coverage %d rank %v reason %q, want 84, ranked, no reason (off-tank pulls are neutral)", ns.Coverage, ns.Rank, ns.UnrankedReason)
	}
	// Score weight kept: 91.3, the score of this night at bf43519f (before
	// the rule), from the dps pull at 75.7 and the off-tank pulls at 100,
	// each weighted by its fight coverage; without the off-tank pulls it
	// would be 75.7.
	if ns.Tenths != model.Some(913) {
		t.Fatalf("night score %v, want 91.3 (off-tank pulls keep their score weight)", ns.Tenths)
	}
}

// A dps who off-tanks one boss only: that pull leaves the coverage and the
// other three bosses decide it (before the rule: (3*84.57+50.91)/4 = 76.16,
// shown as 76). The score keeps the pull at its score weight.
func TestOffTankCoverage_OneBossOnly(t *testing.T) {
	c := config(t)
	ns := offTankDps(t, offTankNight(t, 4, []int{2}, 0), c)
	if ns.Coverage != 84 || !ns.Rank.Present {
		t.Fatalf("one off-tank boss: coverage %d rank %v reason %q, want 84 and ranked", ns.Coverage, ns.Rank, ns.UnrankedReason)
	}
	if ns.Tenths != model.Some(798) {
		t.Fatalf("night score %v, want 79.8 (unchanged from bf43519f)", ns.Tenths)
	}
}

// Every boss pull off-tanked: no boss coverage weight is left. With a trash
// pull he played as dps the night still has a score and its output core part,
// but no boss data to judge: unranked, not enough measured data, never
// coverage below the ranking minimum. Without trash the night never measured
// output, and the core-part reason keeps its precedence.
func TestOffTankCoverage_AllBossPullsOffTank(t *testing.T) {
	c := config(t)
	ns := offTankDps(t, offTankNight(t, 3, []int{0, 1, 2}, 1), c)
	if !ns.Tenths.Present || ns.Rank.Present || ns.UnrankedReason != model.ReasonNotEnoughData {
		t.Fatalf("all bosses off-tanked, one trash pull: score %v rank %v reason %q coverage %d, want a score, unranked, %q", ns.Tenths, ns.Rank, ns.UnrankedReason, ns.Coverage, model.ReasonNotEnoughData)
	}
	// The coverage counts only the trash pull, at its share of the night
	// (before the rule 52, coverage below the ranking minimum). The score
	// (98.8) is unchanged.
	if ns.Coverage != 4 || ns.Tenths != model.Some(988) {
		t.Fatalf("coverage %d score %v, want 4 (0.05 trash share of 84) and 98.8", ns.Coverage, ns.Tenths)
	}
	ns = offTankDps(t, offTankNight(t, 3, []int{0, 1, 2}, 0), c)
	if !ns.Tenths.Present || ns.Rank.Present || ns.UnrankedReason != model.CorePartReason("output") || ns.Coverage != 0 {
		t.Fatalf("all bosses off-tanked, no trash: score %v rank %v reason %q coverage %d, want a score, unranked, %q, coverage 0", ns.Tenths, ns.Rank, ns.UnrankedReason, ns.Coverage, model.CorePartReason("output"))
	}
}

// A real tank is never an off-tank (only a dps row is flagged), so a tank
// night's own rows keep their coverage weight. An off-tank pull merged into a
// tank night role (R2) is neutral there too.
func TestOffTankCoverage_RealTank(t *testing.T) {
	c := config(t)
	var fights []model.Fight
	for i := 0; i < 5; i++ {
		roles := []string{"tank", "tank", "dps"}
		if i == 4 {
			roles = []string{"dps", "tank", "tank"}
		}
		f := at(fixture(roles...), int64(i)*200000, fmt.Sprintf("otcT%d", i), 1)
		if i == 4 {
			markOffTank(t, &f, f.Players[0].ID)
		}
		fights = append(fights, f)
	}
	checkStream(t, model.RunRaid, fights, c)
	got := score.Score(fights, nil, nil, c)
	tank := playerScore(t, got, fights[0].Players[0])
	if fs := tank.Fights[4]; fs.Role != "dps" || !slices.Contains(fs.Flags, offTankFlag) || fs.Coverage != 50 {
		t.Fatalf("premise: last pull %q %v coverage %d, want a dps off-tank row at 50", fs.Role, fs.Flags, fs.Coverage)
	}
	for _, fs := range tank.Fights[:4] {
		if fs.Role != "tank" || slices.Contains(fs.Flags, offTankFlag) || fs.Coverage != 71 {
			t.Fatalf("tank row %q %v coverage %d, want an unflagged tank row at 71", fs.Role, fs.Flags, fs.Coverage)
		}
	}
	if tank.Coverage != 71 || !tank.Rank.Present {
		t.Fatalf("tank night coverage %d rank %v reason %q, want 71 and ranked (the off-tank pull is neutral)", tank.Coverage, tank.Rank, tank.UnrankedReason)
	}
	// The other tank, a real tank on every pull, is untouched.
	if other := playerScore(t, got, fights[0].Players[1]); other.Coverage != 71 || !other.Rank.Present {
		t.Fatalf("other tank coverage %d rank %v, want 71 and ranked", other.Coverage, other.Rank)
	}
}

// An unknown-role player is never an off-tank: marking him changes nothing.
func TestOffTankCoverage_UnknownRoleUnaffected(t *testing.T) {
	c := config(t)
	plain := offTankNight(t, 3, nil, 0)
	marked := offTankNight(t, 3, nil, 0)
	for i := range plain {
		for _, fs := range []*model.Fight{&plain[i], &marked[i]} {
			fs.Roles[fs.Players[4].ID] = "unknown"
		}
		markOffTank(t, &marked[i], marked[i].Players[4].ID)
	}
	a, b := score.Score(plain, nil, nil, c), score.Score(marked, nil, nil, c)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("an off-tank mark on an unknown-role player changed the night")
	}
	for _, ns := range b {
		for _, fs := range ns.Fights {
			if slices.Contains(fs.Flags, offTankFlag) {
				t.Fatalf("an unflaggable row carries %s", offTankFlag)
			}
		}
	}
}

// A player with no boss row in his night role (unknown role on every boss,
// dps on trash) has no off-tank pull: his night keeps the coverage reason,
// never the off-tank one. With the shipped 0.05 trash share a trash-only
// night has no score at all, so the trash share is raised to 0.5 here.
func TestOffTankCoverage_NoBossRowKeepsCoverageReason(t *testing.T) {
	c := config(t)
	c.Scoring.Night.TrashShare, c.Scoring.Night.MaxTrashShare, c.Scoring.Night.MinBossShare = 0.5, 0.5, 0.5
	fights := offTankNight(t, 2, nil, 1)
	for i := 0; i < 2; i++ {
		fights[i].Roles[fights[i].Players[2].ID] = "unknown"
	}
	ns := offTankDps(t, fights, c)
	if len(ns.Fights) != 1 || !ns.Tenths.Present || ns.UnrankedReason != model.ReasonLowCoverage {
		t.Fatalf("trash-only rows: %d rows, score %v, reason %q, want 1 row, a score and %q", len(ns.Fights), ns.Tenths, ns.UnrankedReason, model.ReasonLowCoverage)
	}
}
