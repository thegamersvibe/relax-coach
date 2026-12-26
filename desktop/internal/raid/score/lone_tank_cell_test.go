package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Tank judging A (lone-tank rank): a tank with no other boss holder keeps
// "no second tank to compare with" only while nothing measured him against
// anyone. Once one of his boss-kill tank rows had output scored from an
// outside baseline cell (n >= forever_baseline.min_entries), the normal
// coverage gate decides his rank. Synthetic Forever baseline: boss 42 on
// encounter 3062 has a WARRIOR.protection dps cell with 15 entries.

// cellTankFight is a boss pull of encounter 3062 where player 0 holds the
// boss as the only tank and the others play dps. success is the encounter
// outcome (1 kill, 0 wipe).
func cellTankFight(id string, success int64, roles ...string) model.Fight {
	f := fixture(roles...)
	f.ID, f.EncounterID, f.Success = id, 3062, model.Some(success)
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.protection"}
	return f
}

func loneCellTank(t *testing.T, c cfg.Config, kind model.RunKind, fights ...model.Fight) model.NightScore {
	t.Helper()
	if kind == model.RunRaid {
		checkStream(t, kind, fights, c)
	}
	n := score.NewNight(kind, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	return playerScore(t, n.Result(), fights[0].Players[0])
}

// tankOutput is player 0's output part on fight i.
func tankOutput(t *testing.T, n model.NightScore, i int) model.Part {
	t.Helper()
	for _, p := range n.Fights[i].Parts {
		if p.Name == "output" {
			return p
		}
	}
	t.Fatal("no output part")
	return model.Part{}
}

// TA1: a lone tank whose boss-kill output was scored from an outside cell
// (n >= 15) is no longer "no second tank"; with coverage >= 0.60 he ranks.
func TestLoneTankCellTA1ScoredFromCellRanks(t *testing.T) {
	c := tankCellConfig(t) // shipped min_coverage 0.60; the fixture's tank covers 60
	n := loneCellTank(t, c, model.RunRaid, cellTankFight("kill", 1, "tank", "dps", "dps"))
	if p := tankOutput(t, n, 0); !p.Tenths.Present || p.Baseline != "external:forever-logs:2026-01-02" || p.BaselineEntries != model.Some(15) {
		t.Fatalf("fixture: output not scored from the cell: %+v", p)
	}
	if n.UnrankedReason != "" || !n.Rank.Present {
		t.Fatalf("coverage=%d rank=%v reason=%q, want ranked", n.Coverage, n.Rank, n.UnrankedReason)
	}
}

// TA2: no cell, or a cell under min_entries, keeps the lone-tank reason.
func TestLoneTankCellTA2NoCellStaysLone(t *testing.T) {
	for _, name := range []string{"cell under min_entries", "no cell for the spec", "no cell for the boss"} {
		t.Run(name, func(t *testing.T) {
			c := tankCellConfig(t)
			c.Scoring.Confidence.MinCoverage = .5
			f := cellTankFight("kill", 1, "tank", "dps", "dps")
			switch name {
			case "cell under min_entries":
				c.Scoring.ForeverBaseline.MinEntries = 16
			case "no cell for the spec":
				f.Specs = map[string]string{f.Players[0].ID: "DRUID.bear"}
			case "no cell for the boss":
				f.EncounterID = 7
			}
			n := loneCellTank(t, c, model.RunRaid, f)
			if p := tankOutput(t, n, 0); p.Tenths.Present {
				t.Fatalf("fixture: output scored: %+v", p)
			}
			if n.UnrankedReason != model.ReasonLoneTank || n.Rank.Present {
				t.Fatalf("coverage=%d rank=%v reason=%q, want lone tank", n.Coverage, n.Rank, n.UnrankedReason)
			}
		})
	}
}

// TA3: a cell exists for the boss, but he only wipes (output is not
// applicable on wipes: the snapshot's population is kills), so he stays lone.
func TestLoneTankCellTA3WipesOnlyStayLone(t *testing.T) {
	c := tankCellConfig(t)
	c.Scoring.Confidence.MinCoverage = .5
	n := loneCellTank(t, c, model.RunRaid, cellTankFight("wipe-1", 0, "tank", "dps", "dps"), cellTankFight("wipe-2", 0, "tank", "dps", "dps"))
	if n.UnrankedReason != model.ReasonLoneTank || n.Rank.Present {
		t.Fatalf("coverage=%d rank=%v reason=%q, want lone tank", n.Coverage, n.Rank, n.UnrankedReason)
	}
}

// TA4: with the cell, coverage under the ranking minimum gives the coverage
// reason, not the lone-tank one.
func TestLoneTankCellTA4LowCoverageReason(t *testing.T) {
	c := tankCellConfig(t)
	c.Scoring.Confidence.MinCoverage = .99
	n := loneCellTank(t, c, model.RunRaid, cellTankFight("kill", 1, "tank", "dps", "dps"))
	if !n.Tenths.Present || n.Coverage >= 99 {
		t.Fatalf("fixture: score=%v coverage=%d", n.Tenths, n.Coverage)
	}
	if n.UnrankedReason != model.ReasonLowCoverage || n.Rank.Present {
		t.Fatalf("coverage=%d rank=%v reason=%q, want low coverage", n.Coverage, n.Rank, n.UnrankedReason)
	}
}

// TA5: two boss holders (R3) are unchanged by the cell, and a dungeon run is
// never lone, with or without a cell.
func TestLoneTankCellTA5PairedAndDungeonUnchanged(t *testing.T) {
	c := tankCellConfig(t)
	c.Scoring.Confidence.MinCoverage = .5
	for _, success := range []int64{1, 0} {
		n := loneCellTank(t, c, model.RunRaid, cellTankFight("paired", success, "tank", "tank", "dps"))
		if n.UnrankedReason == model.ReasonLoneTank {
			t.Fatalf("paired success=%d: reason=%q", success, n.UnrankedReason)
		}
	}
	for _, success := range []int64{1, 0} {
		n := loneCellTank(t, c, model.RunDungeon, cellTankFight("dungeon", success, "tank", "dps", "dps"))
		if n.UnrankedReason == model.ReasonLoneTank {
			t.Fatalf("dungeon success=%d: reason=%q", success, n.UnrankedReason)
		}
	}
}

// TA6: a core part missing all night still wins over the cell rule and over
// the lone-tank reason.
func TestLoneTankCellTA6CoreReasonFirst(t *testing.T) {
	c := tankCellConfig(t)
	c.Scoring.Weights.Tank = cfg.PartWeights{Output: 50, Preparation: 50}
	delete(c.Scoring.MeasureWeights, "mechanics")
	n := loneCellTank(t, c, model.RunRaid, cellTankFight("kill", 1, "tank", "dps", "dps"))
	if p := tankOutput(t, n, 0); !p.Tenths.Present {
		t.Fatalf("fixture: output not scored from the cell: %+v", p)
	}
	if n.Rank.Present || n.UnrankedReason != model.CorePartReason("mechanics") {
		t.Fatalf("rank=%v reason=%q", n.Rank, n.UnrankedReason)
	}
}

// Only an outside cell lifts the reason: output scored against a peer on a
// trash pull (a second tank who never tanked a boss) next to a lone boss wipe
// keeps it.
func TestLoneTankCellTrashOutputNeverLifts(t *testing.T) {
	c := tankCellConfig(t)
	c.Scoring.Confidence.MinCoverage = .5
	wipe := cellTankFight("wipe", 0, "tank", "dps", "dps")
	trash := cellTankFight("trash", 1, "tank", "tank", "dps")
	trash.Boss = false
	if p := tankOutput(t, loneCellTank(t, c, model.RunRaid, trash, wipe), 0); !p.Tenths.Present || p.Baseline != "role" {
		t.Fatalf("fixture: trash output not scored against the peer: %+v", p)
	}
	n := loneCellTank(t, c, model.RunRaid, wipe, trash)
	if n.UnrankedReason != model.ReasonLoneTank {
		t.Fatalf("coverage=%d rank=%v reason=%q, want lone tank", n.Coverage, n.Rank, n.UnrankedReason)
	}
}

// Only his TANK rows count: a cell-scored kill he played as dps (nobody held
// the boss) never lifts the reason for his tank night.
func TestLoneTankCellDpsRowNeverLifts(t *testing.T) {
	c := tankCellConfig(t)
	c.Scoring.Confidence.MinCoverage = .5
	kill := cellTankFight("kill", 1, "dps", "dps", "dps")
	n := loneCellTank(t, c, model.RunRaid, cellTankFight("wipe-1", 0, "tank", "dps", "dps"), cellTankFight("wipe-2", 0, "tank", "dps", "dps"), kill)
	var dpsRow model.FightScore
	for _, fs := range n.Fights {
		if fs.FightID == "kill" {
			dpsRow = fs
		}
	}
	scored := false
	for _, p := range dpsRow.Parts {
		scored = scored || p.Name == "output" && p.Tenths.Present && model.IsExternalBaseline(p.Baseline)
	}
	if dpsRow.Role != "dps" || !scored {
		t.Fatalf("fixture: the dps kill row is not cell-scored: %+v", dpsRow)
	}
	if n.UnrankedReason != model.ReasonLoneTank {
		t.Fatalf("coverage=%d rank=%v reason=%q, want lone tank", n.Coverage, n.Rank, n.UnrankedReason)
	}
}
