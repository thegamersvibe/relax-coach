package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Whether a night's boss fights all dropped out is judged by counting them,
// not by their summed weight. With wipe_weight 0 a core-less boss wipe weighs
// nothing, yet the night had a boss fight that dropped out: its score is the
// core-measured pull's, as under stock rules, and its coverage counts the
// wipe at its (zero) weight, so the night stays unranked on coverage. Before
// the count, the zero weight made the night look boss-less, the boss share
// was kept as missing evidence and the score was dropped.
func TestZeroWeightCorelessBossWipeKeepsScore(t *testing.T) {
	stock, zero := config(t), config(t)
	zero.Scoring.Night.WipeWeight = 0
	zero.Scoring.Night.ProgressRule = "off" // E3: the flat wipe weight applies only under "off"
	measured := fixture("dps", "dps")
	p := measured.Players[0]
	pull := measured
	pull.ID, pull.Boss = "trash-pull", false
	wipe := coreless(measured, "boss-wipe-coreless")
	wipe.Success = model.Some(0)
	for _, fights := range [][]model.Fight{{wipe, pull}, {pull, wipe}} {
		ref := playerScore(t, score.Score(fights, nil, nil, stock), p)
		n := playerScore(t, score.Score(fights, nil, nil, zero), p)
		rows, core := rowsOf(n, pull.ID), rowsOf(n, wipe.ID)
		if len(rows) != 1 || rows[0].UnrankedReason != "" || len(core) != 1 || core[0].UnrankedReason != model.CorePartReason("output") {
			t.Fatalf("fixture: pull %+v, wipe %+v", rows, core)
		}
		if !ref.Tenths.Present || ref.Tenths != rows[0].Tenths || ref.UnrankedReason != model.ReasonLowCoverage {
			t.Fatalf("stock oracle: night %v@%d reason=%q, pull %v", ref.Tenths, ref.Coverage, ref.UnrankedReason, rows[0].Tenths)
		}
		if n.Tenths != rows[0].Tenths || n.Coverage != rows[0].Coverage*5/100 || n.Rank.Present || n.UnrankedReason != model.ReasonLowCoverage {
			t.Fatalf("wipe_weight 0: night %v@%d rank=%v reason=%q, want the pull's %v at %d, unranked on coverage", n.Tenths, n.Coverage, n.Rank, n.UnrankedReason, rows[0].Tenths, rows[0].Coverage*5/100)
		}
	}
	// A core-measured boss wipe at zero weight did not drop out: as before,
	// the night keeps the boss share as missing evidence, like a pull alone.
	kept := measured
	kept.ID, kept.Success = "boss-wipe-measured", model.Some(0)
	alone := playerScore(t, score.Score([]model.Fight{pull}, nil, nil, zero), p)
	n := playerScore(t, score.Score([]model.Fight{kept, pull}, nil, nil, zero), p)
	if alone.Tenths.Present || n.Tenths.Present || n.Coverage != alone.Coverage {
		t.Fatalf("measured zero-weight wipe: night %v@%d, pull alone %v@%d, want both unscored", n.Tenths, n.Coverage, alone.Tenths, alone.Coverage)
	}
	// With it, a weighted core-less kill that dropped out still hands the
	// score to the pull, as before the count.
	kill := coreless(measured, "boss-kill-coreless")
	n = playerScore(t, score.Score([]model.Fight{kept, kill, pull}, nil, nil, zero), p)
	if rows := rowsOf(n, pull.ID); len(rows) != 1 || n.Tenths != rows[0].Tenths {
		t.Fatalf("measured zero-weight wipe + core-less kill: night %v, want the pull's", n.Tenths)
	}
	// A core-less trash pull is not a boss fight: a boss-less night keeps the
	// boss share, so the measured pull beside it gives no score.
	trash := coreless(measured, "pull-coreless")
	trash.Boss = false
	if n := playerScore(t, scoreNight(t, model.RunDungeon, []model.Fight{trash, pull}, nil), p); n.Tenths.Present {
		t.Fatalf("boss-less night with a core-less pull: score=%v, want none", n.Tenths)
	}
}

// The night table follows the same count: with trash_share 0, once the only
// boss drops out for a missing core part, the pull carries the whole score
// and the whole table, the same parts a pull-only table shows. Before, the
// table reapplied the zero trash share and showed nothing.
func TestNightTableAfterBossesDropWithZeroTrashShare(t *testing.T) {
	stock, c := config(t), config(t)
	c.Scoring.Night.TrashShare, c.Scoring.Night.MaxTrashShare = 0, 0
	measured := fixture("dps", "dps")
	p := measured.Players[0]
	pull := measured
	pull.ID, pull.Boss = "trash-pull", false
	boss := coreless(measured, "boss-coreless")
	for _, fights := range [][]model.Fight{{boss, pull}, {pull, boss}} {
		n := playerScore(t, score.Score(fights, nil, nil, c), p)
		rows := rowsOf(n, pull.ID)
		if len(rows) != 1 || n.Tenths != rows[0].Tenths || !n.Tenths.Present {
			t.Fatalf("score: night %v, want the pull's %+v", n.Tenths, rows)
		}
		got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
		if err != nil {
			t.Fatal(err)
		}
		want, err := score.NightRoleParts(model.RunRaid, fights, model.NightScore{Fights: rows}, stock)
		if err != nil {
			t.Fatal(err)
		}
		if len(want.Parts) == 0 || !reflect.DeepEqual(got.Parts, want.Parts) {
			t.Fatalf("table parts %v, want the pull's %v", got.Parts, want.Parts)
		}
	}
}

// The count does not reach the all-core-missing fallback: when no fight
// measured the core part, every boss fight is core-less, yet the table keeps
// the boss share, the same table as with no core list at all.
func TestAllCoreMissingNightTableKeepsBossShare(t *testing.T) {
	c, free := config(t), config(t)
	free.Scoring.CoreParts["dps"] = nil
	measured := fixture("dps", "dps")
	p := measured.Players[0]
	boss := coreless(measured, "boss-coreless")
	pull := coreless(measured, "pull-coreless")
	pull.Boss = false
	// A death in the boss makes its mechanics differ from the pull's.
	deaths := []model.Death{mt.DeathOf(p, boss.ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
	for _, fights := range [][]model.Fight{{boss, pull}, {pull, boss}} {
		n := playerScore(t, score.Score(fights, deaths, nil, c), p)
		w := playerScore(t, score.Score(fights, deaths, nil, free), p)
		if n.UnrankedReason != model.CorePartReason("output") || !n.Tenths.Present {
			t.Fatalf("fixture: night %v reason=%q", n.Tenths, n.UnrankedReason)
		}
		got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
		if err != nil {
			t.Fatal(err)
		}
		want, err := score.NightRoleParts(model.RunRaid, fights, w, free)
		if err != nil {
			t.Fatal(err)
		}
		pullOnly, err := score.NightRoleParts(model.RunRaid, fights, model.NightScore{Fights: rowsOf(n, pull.ID)}, c)
		if err != nil {
			t.Fatal(err)
		}
		if len(want.Parts) == 0 || reflect.DeepEqual(want.Parts, pullOnly.Parts) {
			t.Fatalf("oracle: table %v equals the pull's %v", want.Parts, pullOnly.Parts)
		}
		if !reflect.DeepEqual(got.Parts, want.Parts) {
			t.Fatalf("all core missing: table %v, want %v (boss share kept)", got.Parts, want.Parts)
		}
	}
}
