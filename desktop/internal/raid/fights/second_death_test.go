package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The marks of a run's death lines and killing hits. Pull A runs from 1 s to
// 20 s and pull B from 30 s to 60 s, unless a case writes other lines. The rule
// is a stand-in for package cfg's: a hit at 0 health kills, and every such hit
// of a pull without a later death line is open.
func TestSecondDeathMarks(t *testing.T) {
	kills := func(e model.Event) bool { return e.Kind == model.Damage && e.HP.Present && e.HP.V == 0 }
	rule := SpiritRule{MaxMs: 15500, KillingHit: kills, OpenKills: func(f model.Fight) map[string]int64 {
		open := map[string]int64{}
		for _, e := range f.Events {
			if kills(e) {
				open[e.Dst.ID] = e.TimeMs
			} else if e.IsDeath() {
				delete(open, e.Dst.ID)
			}
		}
		return open
	}}
	hit := func(at, hp int64) model.Event {
		e := modeltest.At(at).Src(modeltest.Creature("Invented Foe", 9)).Dst(alia).Spell(81, "Invented Bolt").Damage(20, -1).Build()
		e.InfoUnit, e.HP, e.HPMax = alia.ID, model.Some(hp), model.Some(100)
		return e
	}
	cast := func(at int64) model.Event {
		return model.Event{Kind: model.CastSuccess, TimeMs: at, Src: alia, SpellID: 1}
	}
	castStart := func(at int64) model.Event {
		return model.Event{Kind: model.CastStart, TimeMs: at, Src: alia, SpellID: 1}
	}
	swing := func(at int64, src, dst model.Actor, stream model.Stream) model.Event {
		return model.Event{Kind: model.Damage, Stream: stream, TimeMs: at, Src: src, Dst: dst}
	}
	foe := modeltest.Creature("Invented Foe", 9)
	aura := func(at int64, kind string) model.Event {
		return model.Event{Kind: model.AuraApplied, TimeMs: at, Dst: alia, AuraType: kind, SpellID: 2}
	}
	res := func(at int64) model.Event { return model.Event{Kind: model.Resurrect, TimeMs: at, Dst: alia} }
	died := scopeDeath
	const none, life, seen, spirit, corpse = model.Again(0), model.NoLife, model.SpiritOnly, model.InSpirit, model.Corpse

	for _, x := range []struct {
		name string
		log  []model.Event
		want []model.Again // of the killing hits and death lines, in log order
	}{
		{"one death", []model.Event{hit(5000, 0), died(5010)}, []model.Again{none, none}},
		{"nothing between, spirit's time", []model.Event{died(35000), died(50500)}, []model.Again{none, life | spirit}},
		{"nothing between, past it", []model.Event{died(35000), died(50501)}, []model.Again{none, life}},
		{"earlier stamp", []model.Event{died(35000), died(34000)}, []model.Again{none, life}},
		{"health too soon", []model.Event{died(35000), hit(35499, 50), died(55000)}, []model.Again{none, life}},
		{"health", []model.Event{died(35000), hit(35500, 50), died(55000)}, []model.Again{none, seen}},
		{"health at the spirit's last moment", []model.Event{died(35000), hit(50500, 50), died(55000)}, []model.Again{none, seen}},
		{"health after it", []model.Event{died(35000), hit(50501, 50), died(55000)}, []model.Again{none, none}},
		{"three lines: the time counts from the first", []model.Event{died(35000), died(45000), died(50501)}, []model.Again{none, life | spirit, life}},
		{"no health", []model.Event{died(35000), {Kind: model.Heal, TimeMs: 52000, InfoUnit: alia.ID, HP: model.Some(0)}, died(55000)}, []model.Again{none, life}},
		{"a cast", []model.Event{died(35000), cast(40000), died(45000)}, []model.Again{none, seen | spirit}},
		{"a cast he started", []model.Event{died(35000), castStart(40000), died(45000)}, []model.Again{none, seen | spirit}},
		{"a cast he started, past the spirit's time", []model.Event{died(35000), castStart(50501), died(55000)}, []model.Again{none, none}},
		{"his swing", []model.Event{died(35000), swing(40000, alia, foe, model.SwingSource), died(45000)}, []model.Again{none, seen | spirit}},
		{"his swing, past the spirit's time", []model.Event{died(35000), swing(50501, alia, foe, model.SwingSource), died(55000)}, []model.Again{none, none}},
		{"a swing at him", []model.Event{died(35000), swing(40000, foe, alia, model.SwingSource), died(45000)}, []model.Again{none, life | spirit}},
		{"other damage of his, which can outlive him", []model.Event{died(35000), swing(40000, alia, foe, 0), died(45000)}, []model.Again{none, life | spirit}},
		{"a buff", []model.Event{died(35000), aura(40000, "BUFF"), died(45000)}, []model.Again{none, seen | spirit}},
		{"a debuff", []model.Event{died(35000), aura(40000, "DEBUFF"), died(45000)}, []model.Again{none, life | spirit}},
		{"a resurrection", []model.Event{died(35000), res(40000), died(45000)}, []model.Again{none, none}},
		{"another killing hit", []model.Event{died(35000), hit(44000, 0), died(44999)}, []model.Again{none, none, none}},
		{"a killing hit with the first line", []model.Event{died(35000), hit(36000, 0), died(36010)}, []model.Again{none, none, life | spirit}},
		{"a killing hit long before the line, in the spirit's time", []model.Event{died(35000), hit(44000, 0), died(45000)}, []model.Again{none, none, life | spirit}},
		{"a killing hit long before the line, past it", []model.Event{died(35000), hit(44000, 0), died(51000)}, []model.Again{none, none, none}},
		{"the line ended his spirit, then health", []model.Event{hit(35000, 0), died(45000), hit(45500, 50), died(47000)}, []model.Again{none, none, none}},
		{"the line came with the hit, then health", []model.Event{hit(35000, 0), died(35999), hit(45500, 50), died(47000)}, []model.Again{none, none, seen | spirit}},
		{"the spirit's time counts from the hit", []model.Event{hit(35000, 0), died(45000), died(50501)}, []model.Again{none, none, life}},

		{"open hit of the pull before", []model.Event{hit(18000, 0), pullB, died(33500)}, []model.Again{none, spirit}},
		{"open hit, past the spirit's time", []model.Event{hit(17999, 0), pullB, died(33500)}, []model.Again{none, none}},
		{"open hit, then a resurrection", []model.Event{hit(18000, 0), pullB, res(31000), died(33500)}, []model.Again{none, none}},
		{"open hit, then another", []model.Event{hit(18000, 0), pullB, hit(32000, 0), died(33500)}, []model.Again{none, corpse, spirit}},
		{"open hit, then another with the line", []model.Event{hit(18000, 0), pullB, hit(33000, 0), died(33500)}, []model.Again{none, corpse, none}},
		{"line in the pull before", []model.Event{hit(17000, 50), died(18000), pullB, hit(32000, 0), died(33500)}, []model.Again{none, corpse, life | spirit}},
		{"line in the pull before, hit past the spirit's time, no sign", []model.Event{hit(17000, 50), died(18000), pullB, hit(33501, 0)}, []model.Again{none, corpse}},
		{"the same with a sign", []model.Event{hit(17000, 50), died(18000), pullB, cast(31000), hit(33501, 0)}, []model.Again{none, none}},
		{"the same with a sign, in the spirit's time", []model.Event{hit(17000, 50), died(18000), pullB, cast(31000), hit(33500, 0)}, []model.Again{none, corpse}},
		{"the same with a cast he only started", []model.Event{hit(17000, 50), died(18000), pullB, castStart(31000), hit(33501, 0)}, []model.Again{none, corpse}},
		{"the same with a cast he only started, past the spirit's time", []model.Event{hit(17000, 50), died(18000), pullB, castStart(33501), hit(34000, 0)}, []model.Again{none, none}},
		{"the same with his swing", []model.Event{hit(17000, 50), died(18000), pullB, swing(31000, alia, foe, model.SwingSource), hit(33501, 0)}, []model.Again{none, corpse}},
		{"line and hit in one pull", []model.Event{died(32000), hit(34000, 0)}, []model.Again{none, none}},
	} {
		t.Run(x.name, func(t *testing.T) {
			p := params()
			p.Spirit = rule
			p.DetailsFor = func(model.Fight) bool { return true }
			start, end := modeltest.Encounter(model.Encounter{ID: 8, InstanceID: model.Some(42)}, 30000, 60000)
			log := []model.Event{modeltest.At(1).Zone(42, "Invented Halls", 2).Build()}
			open := false
			for _, e := range x.log {
				if !open && e.TimeMs >= 30000 {
					log, open = append(log, start), true
				}
				if e.Kind != model.EncounterStart {
					log = append(log, e)
				}
			}
			if !open {
				log = append(log, start)
			}
			log = append(log, end)
			got := build(t, log, p)
			if len(got.Runs) != 1 {
				t.Fatalf("%d runs, want 1", len(got.Runs))
			}
			var marks []model.Again
			for _, f := range got.Runs[0].Fights {
				for _, e := range f.Events {
					if e.IsDeath() || kills(e) {
						marks = append(marks, e.Again)
					} else if e.Again != 0 {
						t.Errorf("a mark %d on %v", e.Again, e.Kind)
					}
				}
			}
			if len(marks) != len(x.want) {
				t.Fatalf("marks %04b, want %04b", marks, x.want)
			}
			for i := range marks {
				if marks[i] != x.want[i] {
					t.Errorf("line %d: marks %04b, want %04b", i, marks, x.want)
				}
			}
		})
	}
}

// A spirit acts during the logger's /reload too. Those lines show a player
// alive, but inside the spirit's time they make no new death of a later hit.
func TestReloadLineKeepsTheCorpse(t *testing.T) {
	kills := func(e model.Event) bool { return e.Kind == model.Damage && e.HP.Present && e.HP.V == 0 }
	zone := func(at int64) model.Event { return modeltest.At(at).Zone(42, "Invented Halls", 2).Build() }
	hit := func(at, hp int64) model.Event {
		e := modeltest.At(at).Src(modeltest.Creature("Invented Foe", 9)).Dst(alia).Spell(81, "Invented Bolt").Damage(20, -1).Build()
		e.InfoUnit, e.HP, e.HPMax = alia.ID, model.Some(hp), model.Some(100)
		return e
	}
	for _, x := range []struct {
		name string
		line model.Event
		want model.Again
	}{
		{"nothing", model.Event{Kind: model.CastFailed}, model.Corpse},
		{"a cast", model.Event{Kind: model.CastSuccess, Src: alia, SpellID: 1}, model.Corpse},
		{"health", model.Event{Kind: model.CastFailed, InfoUnit: alia.ID, HP: model.Some(50)}, model.Corpse},
		{"a buff", model.Event{Kind: model.AuraApplied, Dst: alia, AuraType: "BUFF", SpellID: 2}, model.Corpse},
		{"a resurrection", model.Event{Kind: model.Resurrect, Dst: alia}, 0},
	} {
		t.Run(x.name, func(t *testing.T) {
			p := params()
			p.Spirit = SpiritRule{MaxMs: 15500, KillingHit: kills}
			p.DetailsFor = func(model.Fight) bool { return true }
			x.line.TimeMs = 20000
			log := []model.Event{headerAt(0, nil), zone(1), hit(17000, 50), scopeDeath(18000), headerAt(19000, nil), x.line, zone(21000), hit(33501, 0)}
			var marks []model.Again
			for _, r := range build(t, log, p).Runs {
				for _, f := range r.Fights {
					for _, e := range f.Events {
						if kills(e) {
							marks = append(marks, e.Again)
						}
					}
				}
			}
			if len(marks) != 1 || marks[0] != x.want {
				t.Errorf("marks %04b, want [%04b]", marks, x.want)
			}
		})
	}
}

var pullB = model.Event{Kind: model.EncounterStart, TimeMs: 30000}

// Two raids, and a stay outside: what the run remembers ends with the run, and
// a player can come back alive while the logger is outside.
func TestSecondDeathAcrossRunsAndOutside(t *testing.T) {
	zone := func(at, id int64) model.Event { return modeltest.At(at).Zone(id, "Invented Halls", 2).Build() }
	outside := func(at int64) model.Event { return modeltest.At(at).Zone(0, "Invented Fields", 0).Build() }
	hit := func(at int64) model.Event {
		return modeltest.At(at).Src(modeltest.Creature("Invented Foe", 9)).Dst(alia).Spell(81, "Invented Bolt").Damage(20, -1).Build()
	}
	cast := model.Event{Kind: model.CastSuccess, TimeMs: 7000, Src: alia, SpellID: 1}
	for _, x := range []struct {
		name string
		log  []model.Event
		want model.Again // of the last death line
	}{
		{"one run", []model.Event{zone(1, 42), hit(4000), scopeDeath(5000), hit(8000), scopeDeath(9000)}, model.NoLife | model.InSpirit},
		{"the next run", []model.Event{zone(1, 42), hit(4000), scopeDeath(5000), zone(6000, 43), hit(8000), scopeDeath(9000)}, 0},
		{"outside and back", []model.Event{zone(1, 42), hit(4000), scopeDeath(5000), outside(6000), zone(7500, 42), hit(8000), scopeDeath(9000)}, model.NoLife | model.InSpirit},
		{"a /reload", []model.Event{headerAt(0, nil), zone(1, 42), hit(4000), scopeDeath(5000), headerAt(6000, nil), zone(7500, 42), hit(8000), scopeDeath(9000)}, model.NoLife | model.InSpirit},
		{"a resurrection before the /reload's zone line", []model.Event{headerAt(0, nil), zone(1, 42), hit(4000), scopeDeath(5000), headerAt(6000, nil), {Kind: model.Resurrect, TimeMs: 7000, Dst: alia}, zone(7500, 42), hit(8000), scopeDeath(9000)}, 0},
		{"a cast while outside", []model.Event{zone(1, 42), hit(4000), scopeDeath(5000), outside(6000), cast, zone(7500, 42), hit(8000), scopeDeath(9000)}, model.SpiritOnly | model.InSpirit},
	} {
		t.Run(x.name, func(t *testing.T) {
			p := params()
			p.Spirit = SpiritRule{MaxMs: 15500}
			p.DetailsFor = func(model.Fight) bool { return true }
			var marks []model.Again
			for _, r := range build(t, x.log, p).Runs {
				for _, f := range r.Fights {
					for _, e := range f.Events {
						if e.IsDeath() {
							marks = append(marks, e.Again)
						}
					}
				}
			}
			if len(marks) != 2 || marks[0] != 0 || marks[1] != x.want {
				t.Errorf("marks %04b, want [0 %04b]", marks, x.want)
			}
		})
	}
}
