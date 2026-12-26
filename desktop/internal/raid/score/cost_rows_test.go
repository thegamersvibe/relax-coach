package score_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The other ways a pull is scored again: a tank whose row waited for the
// night's survival value, aggro, missing enchants, a healer whose Utility is
// chosen anew, and unanswered dry episodes. The cost is always what a full re-score gives, and asking
// for it changes nothing that was published.
func TestCostEqualsARescoreOnEveryPath(t *testing.T) {
	boss := func(f model.Fight) model.Actor { return model.Actor{ID: f.BossUnits[0]} }
	hit := func(f model.Fight, at int64, p model.Actor) model.Event {
		return mt.At(at).Src(boss(f)).Dst(p).Spell(900, "Synthetic hit").Damage(30000, 0).Build()
	}
	isHit := func(e model.Event) bool { return e.SpellID == 900 }
	inOrder := func(f model.Fight) model.Fight { // a backward step leaves avoidable damage unmeasured
		slices.SortStableFunc(f.Events, func(a, b model.Event) int { return int(a.TimeMs - b.TimeMs) })
		return f
	}

	var survival []model.Fight
	for _, f := range []model.Fight{w3Pull("a", 12, 8, 2), w3Pull("b", 0, 0, 0), w3Pull("c", 3, 17, 6)} {
		p := f.Players[0]
		f.Events = append(f.Events, maxHealth(p, 111000, 100000), hit(f, 112000, p))
		survival = append(survival, inOrder(f))
	}

	aggro := fixture("dps", "tank")
	swing := func(e model.Event) bool { return e.Stream == model.SwingLanded }
	for _, at := range []int64{111000, 125000} {
		aggro.Events = append(aggro.Events, mt.At(at).Src(boss(aggro)).Dst(aggro.Players[0]).Damage(1000, 0).Landed().Build())
	}

	bare, full := fixture("dps", "tank"), fixture("dps", "tank")
	bare.Combatants = []model.Combatant{worn(bare.Players[0].ID, enchantSlots[:2]...)}
	full.Combatants = []model.Combatant{worn(full.Players[0].ID)}

	healer := func(cured int) model.Fight {
		_, a, _, d := manaFight()
		f := dispelPull("heal", 9, cured, a)
		f.Events = append(f.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build(), maxHealth(a, 101500, 100000), hit(f, 140000, a))
		return inOrder(f)
	}

	// Dry twice, more than a potion's cooldown apart. A heal is cast at each
	// potion's time either way, so Activity stays the same.
	dry := func(potions ...int64) []model.Fight {
		f, a, b, _ := manaFight()
		f.EndMs, f.DurationMs = 400000, model.Some(300000)
		f.Events = append(f.Events, manaAt(101000, b, 60), manaAt(101000, a, 50), manaAt(120000, a, 5), manaAt(130000, a, 50), manaAt(300000, a, 5), manaAt(310000, a, 50))
		f.Events = append(f.Events, castBy(121000, a, flashHeal), castBy(301000, a, flashHeal))
		for _, at := range potions {
			f.Events = append(f.Events, castBy(at, a, majorManaPotion))
		}
		return []model.Fight{inOrder(f)}
	}
	// The same with overheal above his peer's and a death in range while dry:
	// the wasted mana stays in the score.
	wasteful := func(potions ...int64) []model.Fight {
		f := dry(potions...)[0]
		a, b, dps := f.Players[0], f.Players[1], f.Players[2]
		f.Specs = map[string]string{a.ID: "PRIEST.holy", b.ID: "PRIEST.holy"}
		f.Events = append(f.Events, mt.At(102000).Src(a).Dst(dps).Heal(1000, 1000).Build(), mt.At(102000).Src(b).Dst(dps).Heal(1000, 100).Build(), mt.At(125000).Src(dps).Dst(dps).Died(0).Build())
		return []model.Fight{inOrder(f)}
	}

	for _, x := range []struct {
		name      string
		fs, clean []model.Fight
		c         cfg.Config
		m         score.Mistake
		melee     bool
	}{
		{name: "tank survival", fs: survival, clean: without(survival, isHit), c: withRule(w3Config(t), perSpell(900)), m: score.Mistake{Spells: []int64{900}}, melee: true},
		{name: "aggro", fs: []model.Fight{aggro}, clean: without([]model.Fight{aggro}, swing), c: config(t), m: score.Mistake{Aggro: true}},
		{name: "missing enchants", fs: []model.Fight{bare}, clean: []model.Fight{full}, c: config(t), m: score.Mistake{Prep: true}},
		{name: "healer, few dispels", fs: []model.Fight{healer(4)}, clean: without([]model.Fight{healer(4)}, isHit), c: withRule(manaConfig(t), perSpell(900)), m: score.Mistake{Spells: []int64{900}}},
		{name: "healer, all dispels", fs: []model.Fight{healer(9)}, clean: without([]model.Fight{healer(9)}, isHit), c: withRule(manaConfig(t), perSpell(900)), m: score.Mistake{Spells: []int64{900}}},
		{name: "dry, nothing used", fs: dry(), clean: dry(121000, 301000), c: manaConfig(t), m: score.Mistake{Dry: true}},
		{name: "dry, and mana wasted", fs: wasteful(), clean: wasteful(121000, 301000), c: manaConfig(t), m: score.Mistake{Dry: true}},
		{name: "dry, one of two answered", fs: dry(121000), clean: dry(121000, 301000), c: manaConfig(t), m: score.Mistake{Dry: true}},
	} {
		t.Run(x.name, func(t *testing.T) {
			p := x.fs[0].Players[0]
			n, out := costNight(x.fs, x.c, x.melee)
			before, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			_, clean := costNight(x.clean, x.c, x.melee)
			had, has := playerScore(t, out, p).Tenths, playerScore(t, clean, p).Tenths
			if !had.Present || !has.Present || has.V <= had.V {
				t.Fatalf("control: night %v, without the mistake %v: it must cost something", had, has)
			}
			for range 2 { // asking twice gives the same answer
				if got := n.Cost(p.ID, x.m); got != model.Some(has.V-had.V) {
					t.Errorf("cost %v, a re-score gives %d (%d to %d)", got, has.V-had.V, had.V, has.V)
				}
			}
			if after, _ := json.Marshal(out); string(after) != string(before) {
				t.Error("asking for a cost changed the published night")
			}
		})
	}
}

// Another mistake does not answer the dry episodes.
func TestCostOfAnotherMistakeLeavesManaAlone(t *testing.T) {
	f, a, b, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(101000, b, 60), manaAt(120000, a, 5))
	n, _ := costNight([]model.Fight{f}, manaConfig(t), false)
	if dry := n.Cost(a.ID, score.Mistake{Dry: true}); !dry.Present || dry.V <= 0 {
		t.Fatalf("control: the dry episode costs %v", dry)
	}
	if got := n.Cost(a.ID, score.Mistake{Splash: true}); got != model.Some(0) {
		t.Errorf("carrier splash he never had costs %v", got)
	}
}

type rowPull struct {
	kill            bool
	secs, hits, amt int64
	spell, hp       int64
}

func rowNight(ps []rowPull, leaveOut int64) (fs []model.Fight) {
	for i, p := range ps {
		ok := int64(0)
		if p.kill {
			ok = 1
		}
		f := adviceBattalion(fmt.Sprintf("p%d", i), int64(i)*300000, ok)
		end := f.StartMs + p.secs*1000
		var ev []model.Event
		for _, e := range f.Events {
			if e.SpellID == boulderToss || e.SpellID == felFire || e.TimeMs > end {
				continue
			}
			if e.HPMax.Present {
				e.HPMax = model.Some(p.hp)
			}
			ev = append(ev, e)
		}
		if p.spell != leaveOut {
			src := model.Actor{ID: "Creature-0-0-0-0-250080-00000001", Name: "Commander", Flags: 0xa48}
			if p.spell == boulderToss {
				src = model.Actor{Name: "Boulder", Flags: 0xa48}
			}
			for k := range p.hits {
				if p.spell == boulderToss {
					src.ID = fmt.Sprintf("Creature-0-0-0-0-263934-0000001%d", k)
				}
				h := fbHit(20000+k*1000, src, fbP(1), p.spell, p.amt)
				h.TimeMs += int64(i) * 300000
				ev = append(ev, h)
			}
		}
		slices.SortStableFunc(ev, func(a, b model.Event) int { return int(a.TimeMs - b.TimeMs) })
		f.Events, f.EndMs, f.DurationMs = ev, end, model.Some(p.secs*1000)
		fs = append(fs, f)
	}
	return fs
}

const boulderToss, felFire int64 = 1291088, 1313148

// Short pulls, different health and several hits, in both orders of the
// night: the advice names whichever ability a re-score says cost more, with
// that number.
func TestAdviceNamesTheCostlierAbilityOnMixedPulls(t *testing.T) {
	c := config(t)
	const B, F = boulderToss, felFire
	for i, r := range [][]rowPull{
		{{false, 40, 1, 7000, B, 10000}, {true, 60, 3, 1800, F, 11000}},
		{{false, 40, 5, 2100, F, 10000}, {false, 40, 4, 1800, F, 10000}, {true, 60, 2, 6000, B, 10000}},
		{{false, 60, 5, 2100, F, 10000}, {false, 40, 4, 1800, F, 10000}, {true, 60, 2, 6000, B, 10000}},
		{{false, 40, 5, 2100, F, 10000}, {false, 60, 4, 1800, F, 10000}, {true, 60, 2, 6000, B, 10000}},
		{{false, 60, 4, 1900, F, 10000}, {false, 60, 4, 1900, F, 10000}, {true, 60, 2, 6500, B, 10000}},
		{{false, 60, 1, 5000, B, 8000}, {true, 60, 4, 1850, F, 12000}},
		{{false, 40, 1, 7000, B, 10000}, {true, 60, 4, 2000, F, 10000}},
	} {
		for _, order := range []string{"wipes first", "kill first"} {
			t.Run(fmt.Sprintf("row %d, %s", i+1, order), func(t *testing.T) {
				if order == "kill first" {
					r = append([]rowPull{r[len(r)-1]}, r[:len(r)-1]...)
				}
				night, _, next := adviceFor(t, c, rowNight(r, 0), nil)
				gain := func(id int64) int64 {
					return playerScore(t, score.Score(rowNight(r, id), nil, nil, c), fbP(1)).Tenths.V - night.V
				}
				b, f := gain(B), gain(F)
				name, cost := "Boulder Toss", b
				if f > b {
					name, cost = "Fel Fire", f
				}
				if b == f || cost < 10 {
					t.Fatalf("control: Boulder Toss +%d, Fel Fire +%d must differ and reach a point", b, f)
				}
				if len(next) == 0 || !strings.HasPrefix(next[0], "Move out of "+name+": ") || !strings.HasSuffix(next[0], fmt.Sprintf(" (−%d.%d points)", cost/10, cost%10)) {
					t.Errorf("next %q, but Boulder Toss +%d and Fel Fire +%d tenths", next, b, f)
				}
			})
		}
	}
}
