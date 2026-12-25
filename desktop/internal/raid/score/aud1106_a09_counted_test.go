package score

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Exercise the metadata boundary at Result with the same boss and Counts
// maps Night.Fight builds. In both directions the wipe must be invisible.
func TestA09CountedMetadata(t *testing.T) {
	var c cfg.Config
	c.Scoring.Night.KillsOnly = true
	c.Scoring.Night.KillWeight = 1
	c.Scoring.CoreParts = map[string][]string{"dps": {"output"}}
	fights := []model.Fight{{ID: "k", Boss: true, Success: model.Some(1)}, {ID: "w", Boss: true, Success: model.Some(0)}, {ID: "t"}, {ID: "u", Boss: true}}
	n := Night{runKind: model.RunRaid, boss: map[string]bool{}, counts: map[string]bool{}}
	for _, f := range fights {
		n.boss[f.ID] = f.Boss
		n.counts[f.ID] = Counts(n.runKind, f, c)
	}
	for mask := 0; mask < 16; mask++ {
		row := model.NightScore{UnrankedReason: model.CorePartReason("output")}
		for i, f := range fights {
			p := model.Part{Name: "output"}
			u := model.Part{Name: "utility", NotBuilt: true}
			if mask&(1<<i) != 0 {
				p.Evidence.Text = model.OutputFormUnclear
				u = model.Part{Name: "utility", Tenths: model.Some(800)}
			}
			fs := model.FightScore{FightID: f.ID, Role: "dps", Parts: []model.Part{p, u}}
			fs.UnrankedReason = coreReason(fs, c)
			row.Fights = append(row.Fights, fs)
		}
		n.setNightMetadata(&row, "dps", true)
		sum, err := NightRoleParts(n.runKind, fights, row, c)
		if err != nil {
			t.Fatal(err)
		}
		if got := row.OutputFormUnclearOnEveryPull(); got != (mask&1 != 0) {
			t.Errorf("mask %d: unclear=%v, only k should decide", mask, got)
		}
		if got := row.ExcludedParts(); !slices.Equal(got, sum.ExcludedParts) || slices.Contains(got, "utility") != (mask&1 == 0) {
			t.Errorf("mask %d: exclusions %v vs table %v", mask, got, sum.ExcludedParts)
		}
		if len(row.Fights) != 4 {
			t.Fatal("lost fight detail")
		}
	}
}

func TestA09DroppedMetadata(t *testing.T) {
	var c cfg.Config
	c.Scoring.Night.KillWeight = 1
	c.Scoring.CoreParts = map[string][]string{"dps": {"output"}}
	fights := []model.Fight{{ID: "k", Boss: true}, {ID: "drop", Boss: true}}
	row := model.NightScore{Fights: []model.FightScore{
		{FightID: "k", Role: "dps", Parts: []model.Part{{Name: "output", Tenths: model.Some(700)}}},
		{FightID: "drop", Role: "dps", UnrankedReason: model.CorePartReason("output"), Parts: []model.Part{{Name: "mechanics", Tenths: model.Some(700)}, {Name: "utility", NotBuilt: true}}},
	}}
	n := Night{runKind: model.RunRaid, boss: map[string]bool{"k": true, "drop": true}, counts: map[string]bool{"k": true, "drop": true}}
	n.setNightMetadata(&row, "dps", false)
	sum, err := NightRoleParts(model.RunRaid, fights, row, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.ExcludedParts) != 0 || len(row.ExcludedParts()) != 0 {
		t.Fatalf("dropped pull poisoned table %v or header %v", sum.ExcludedParts, row.ExcludedParts())
	}
}
