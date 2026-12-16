package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// T3 lock (hermes ruling 16 Dec): a 3489-shaped kill lists a melee unit beside
// the snapshot's boss. The dps window still ends at the death of the
// baseline file's own bossId, never at an earlier death of the melee unit:
// boss_units change tank exposure, not the outside-cell death line.
func TestForeverDeathLineIgnoresMeleeUnit(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps")
	f.EncounterID = 3489
	*c.Forever.Bosses[0].EncounterID = 3489
	p := f.Players[0]
	f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
	melee := mt.Creature("Synthetic Claw", 271308)
	f.BossUnits = append(f.BossUnits, melee.ID)
	f.Events = append(f.Events,
		mt.At(120000).Dst(melee).Died(0).Build(),
		mt.At(150000).Dst(mt.Creature("Training Colossus", 42)).Died(0).Build())
	got := score.Score([]model.Fight{f}, nil, nil, c)
	if len(got) != 1 {
		t.Fatalf("players: %+v", got)
	}
	out := part(t, got[0], "output")
	if out.Baseline != "external:forever-logs:2026-01-02" || out.Evidence.Counts["compared_ms"] != 50000 {
		t.Fatalf("death line moved with the melee unit: %+v", out)
	}
}
