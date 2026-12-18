package score_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.10.5 section 12: the officers' "Kills only" night score. Boss
// wipes and trash leave the night (rows filtered, not only zero-weighted);
// fight rows stay as they are.

func killsOnlyConfig(t *testing.T) cfg.Config {
	t.Helper()
	c := config(t)
	c.Scoring.Night.KillsOnly = true
	c.Scoring.Night.TrashShare, c.Scoring.Night.WipeWeight, c.Scoring.Night.FarmWipeWeight = 0, 0, 0
	c.Scoring.Night.ProgressRule = "off"
	return c
}

func killWipeTrash() (kill, wipe, trash model.Fight) {
	kill = fixture("dps", "dps")
	wipe, trash = kill, kill
	wipe.ID, wipe.Success = "boss-wipe", model.Some(0)
	trash.ID, trash.Boss = "trash-pull", false
	return kill, wipe, trash
}

// KO2/KO3: the night is the kill's alone; the wipe and trash rows stay.
func TestKillsOnlyNightIsTheKills(t *testing.T) {
	c := killsOnlyConfig(t)
	kill, wipe, trash := killWipeTrash()
	p := kill.Players[0]
	ref := playerScore(t, score.Score([]model.Fight{kill}, nil, nil, c), p)
	fights := []model.Fight{wipe, kill, trash}
	n := playerScore(t, score.Score(fights, nil, nil, c), p)
	if !ref.Tenths.Present || n.Tenths != ref.Tenths || n.Coverage != ref.Coverage {
		t.Fatalf("night %v@%d, want the kill's %v@%d", n.Tenths, n.Coverage, ref.Tenths, ref.Coverage)
	}
	if len(n.Fights) != 3 {
		t.Fatalf("fight rows must stay: %d", len(n.Fights))
	}
	w, _ := score.NightContributing(model.RunRaid, fights, n, "dps", c)
	if got := slices.Sorted(maps.Keys(w)); !slices.Equal(got, []string{kill.ID}) {
		t.Fatalf("contributing %v, want the kill only", got)
	}
	if !score.Counts(model.RunRaid, kill, c) || score.Counts(model.RunRaid, wipe, c) || score.Counts(model.RunRaid, trash, c) || !score.Counts(model.RunDungeon, trash, c) {
		t.Fatal("Counts predicate")
	}
	if off := config(t); !score.Counts(model.RunRaid, wipe, off) || !score.Counts(model.RunRaid, trash, off) {
		t.Fatal("mode off counts every row")
	}
}

// KO4: the dropped-boss fallback must not score the night from trash.
func TestKillsOnlyNoTrashFallback(t *testing.T) {
	c := killsOnlyConfig(t)
	measured, _, trash := killWipeTrash()
	kill := coreless(measured, "boss-kill-coreless")
	// The kill alone is a core-less night (its all-fights score, unranked);
	// trash beside it must change nothing, where mode off hands it the score.
	alone := playerScore(t, score.Score([]model.Fight{kill}, nil, nil, c), measured.Players[0])
	n := playerScore(t, score.Score([]model.Fight{kill, trash}, nil, nil, c), measured.Players[0])
	if n.Tenths != alone.Tenths || n.Coverage != alone.Coverage || n.UnrankedReason != alone.UnrankedReason || n.Rank.Present {
		t.Fatalf("a core-less kill handed the night to trash: %v@%d %q, alone %v@%d %q", n.Tenths, n.Coverage, n.UnrankedReason, alone.Tenths, alone.Coverage, alone.UnrankedReason)
	}
	if mix := playerScore(t, score.Score([]model.Fight{kill, trash}, nil, nil, config(t)), measured.Players[0]); mix.Tenths == alone.Tenths {
		t.Fatal("fixture: mode off must differ (the trash fallback)")
	}
}

// KO5: no kill tonight: no score, never 0, reason "no boss kill counted".
func TestKillsOnlyNoKills(t *testing.T) {
	c := killsOnlyConfig(t)
	_, wipe, trash := killWipeTrash()
	for _, n := range score.Score([]model.Fight{wipe, trash}, nil, nil, c) {
		if n.Tenths.Present || n.Rank.Present || n.UnrankedReason != model.ReasonNoKills || len(n.Fights) != 2 {
			t.Fatalf("no kills: %v rank %v reason %q rows %d", n.Tenths, n.Rank, n.UnrankedReason, len(n.Fights))
		}
	}
	if model.ReasonNoKills != "no boss kill counted tonight" || !slices.Contains(model.UnrankedReasons(), model.ReasonNoKills) {
		t.Fatal("ReasonNoKills is a listed reason")
	}
}
