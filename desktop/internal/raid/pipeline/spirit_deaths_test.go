package pipeline

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.12.0, fix 2: a priest's death row is stamped at the hit that
// killed him. "Killed by" stays filled, with that hit and not what struck his
// spirit; his later, normal death keeps its own row.
func TestSpiritDeathRowKeepsKilledBy(t *testing.T) {
	c := testConfig(t)
	p, boss := mt.Player("Sample-One"), mt.Creature("Practice Sentinel", 42)
	hit := func(at, hp, amount int64, name string) model.Event {
		e := mt.At(at).Src(boss).Dst(p).Spell(amount, name).Damage(amount, -1).Build()
		e.InfoUnit, e.HP, e.HPMax = p.ID, model.Some(hp), model.Some(1000)
		return e
	}
	died := func(at int64) model.Event { return mt.At(at).Dst(p).Died(0).Build() }
	f := model.Fight{ID: "synthetic", Boss: true, Name: "Trial", Players: []model.Actor{p}, Classes: map[string]string{p.ID: "PRIEST"},
		Events: []model.Event{hit(9000, 400, 11, "First Bolt"), hit(10000, 0, 22, "Killing Bolt"), hit(24000, 700, 33, "Spirit Bolt"), died(25000),
			{TimeMs: 26000, Kind: model.Resurrect, Dst: p}, hit(30000, 0, 44, "Second Bolt"), died(30001)}}
	rows := DeathRows(f, []model.Death{{Player: p, FightID: f.ID, TimeMs: 10000}, {Player: p, FightID: f.ID, TimeMs: 30001}}, c)
	if len(rows) != 2 || rows[0].KilledBy != "Killing Bolt" || rows[0].killAmount != 22 || rows[0].killMaxHP != 1000 || rows[1].KilledBy != "Second Bolt" {
		t.Fatalf("rows %+v", rows)
	}
}
