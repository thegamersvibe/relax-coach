package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.12.0, fix 2: the death of a priest who became a spirit is
// published at the hit that killed him, with its recap still filled.
func TestPublishedSpiritDeathKeepsRecap(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	f.EndMs, f.DurationMs = 40000, model.Some(30000)
	f.Classes = map[string]string{p.ID: "PRIEST"}
	e := mt.At(18000).Src(mt.Creature("Practice Sentinel", 42)).Dst(p).Spell(81, "Killing Bolt").Damage(20, -1).Build()
	e.InfoUnit, e.HP, e.HPMax = p.ID, model.Some(0), model.Some(100)
	f.Events = append(f.Events, e, mt.At(33000).Dst(p).Died(0).Build())
	ds, _, _, err := death.Review(*f, f.EndMs, in.Config)
	if err != nil {
		t.Fatal(err)
	}
	in.Result.Deaths = ds
	_, s := parsedFight(t, in)
	rows := s["deaths"].([]any)
	if len(rows) != 1 {
		t.Fatalf("deaths %v", rows)
	}
	d := rows[0].(map[string]any)
	recap := d["recap"].([]any)
	if d["atMs"] != float64(8000) || len(recap) != 1 || recap[0].(map[string]any)["spell"] != "Killing Bolt" {
		t.Fatalf("death %v, want the killing hit at 8000 with its recap", d)
	}
}
