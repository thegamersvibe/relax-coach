package death

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// corpseUntil (the unhealed rule's first non-corpse line) agrees with the
// shared corpse state: each of the victim's lines in the death window is
// before it exactly when cfg.CorpseHits lists it. A resurrection that is
// never accepted leaves him a corpse through his death line (cfg.Corpses
// lists that line too), so the first non-corpse line is c.end+1 and a health
// sample on the death line is no sample.
func TestCorpseUntilMatchesCfgCorpseHits(t *testing.T) {
	victim := modeltest.Player("Synthetic-victim-PvP-EU")
	healer := modeltest.Player("Synthetic-healer-PvP-EU")
	boss := modeltest.Creature("Synthetic boss", 71)
	died := func(at int64) model.Event { return modeltest.At(at).Dst(victim).Died(0).Build() }
	hit := func(at int64) model.Event {
		return modeltest.At(at).Src(boss).Dst(victim).Spell(699, "Synthetic ability").Damage(100, -1).Build()
	}
	rez := func(at int64) model.Event {
		e := modeltest.At(at).Src(healer).Dst(victim).Spell(20748, "Synthetic resurrection").Build()
		e.Kind = model.Resurrect
		return e
	}
	sample := func(at, hp int64) model.Event {
		return model.Event{TimeMs: at, InfoUnit: victim.ID, HP: model.Some(hp), HPMax: model.Some(10000)}
	}
	for _, tc := range []struct {
		name string
		ev   []model.Event
		want func(end int) int // corpseUntil for c.end = end (the window starts at line 0)
	}{
		{"never_accepted", []model.Event{died(2000), hit(3000), rez(4000), sample(4100, 0), hit(5000), died(7510)}, func(end int) int { return end + 1 }},
		{"accepted", []model.Event{died(2000), hit(3000), rez(4000), sample(4100, 5000), hit(5000), died(7510)}, func(int) int { return 2 }},
		{"accepted_late", []model.Event{died(2000), hit(3000), rez(4000), sample(4100, 0), sample(4500, 5000), hit(5000), died(7510)}, func(int) int { return 4 }},
		{"no_rez_line", []model.Event{died(2000), hit(3000), hit(5000), died(7510)}, func(int) int { return 0 }},
		{"no_previous_death", []model.Event{hit(3000), hit(5000), died(7510)}, func(int) int { return 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := model.Fight{Players: []model.Actor{victim, healer}, BossUnits: []string{boss.ID}, Roles: map[string]string{victim.ID: "dps", healer.ID: "healer"}, Events: tc.ev}
			v := newView(f)
			end := len(tc.ev) - 1
			c := context{view: v, victim: victim, at: tc.ev[end].TimeMs, end: end, params: cfg.Death{WindowMs: 100000}}
			c.start, c.window = v.deathWindow(victim.ID, 0, c.end)
			c.start = 0 // the whole fight: the corpse of the first death is inside
			until := corpseUntil(&c)
			if want := tc.want(end); until != want {
				t.Fatalf("corpseUntil = %d, want %d", until, want)
			}
			corpses := cfg.CorpseHits(tc.ev)
			for i := c.start; i <= c.end; i++ {
				if tc.ev[i].Dst.ID != victim.ID || tc.ev[i].IsDeath() && i < c.end {
					continue
				}
				if (i >= c.start && i < until && i > firstDeath(tc.ev)) != corpses[i] {
					t.Fatalf("line %d: before corpseUntil=%v, cfg.CorpseHits=%v", i, i < until, corpses[i])
				}
			}
		})
	}
}

func firstDeath(ev []model.Event) int {
	for i, e := range ev[:len(ev)-1] {
		if e.IsDeath() {
			return i
		}
	}
	return len(ev)
}
