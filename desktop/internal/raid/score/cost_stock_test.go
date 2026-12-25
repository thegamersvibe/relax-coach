package score_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The bags were short on the first pull and full before the second. The first
// pull is still charged, so the Preparation line names what was short there,
// and its number is a re-score with exactly the named things fixed.
func TestPrepareLineNamesAnEarlyShortage(t *testing.T) {
	const slots = "enchant back, chest, feet, hands, main_hand, wrist"
	p := fbP(1)
	bags := func(first bool, lacks ...string) model.PrepReport {
		r := stock(p)
		r.Consumables = slices.DeleteFunc(r.Consumables, func(x model.PrepConsumable) bool { return slices.Contains(lacks, x.Category) })
		if !first {
			r.Stamped, r.SenderClock = 390, 380
		}
		return r
	}
	for _, x := range []struct {
		name       string
		lacks      []string // what the bags lack before the first pull
		bare       bool     // enchants missing all night
		weightless bool     // the first pull is trash that weighs nothing
		want       string
		fixBags    bool // the line names the bags
	}{
		{name: "potions and food", lacks: []string{"potion", "food"}, want: "bring potions; bring food", fixBags: true},
		{name: "potions, food and enchants", lacks: []string{"potion", "food"}, bare: true, want: "bring potions; bring food; " + slots, fixBags: true},
		{name: "food and enchants", lacks: []string{"food"}, bare: true, want: "bring food; " + slots, fixBags: true},
		{name: "short only on a pull that weighs nothing", lacks: []string{"potion", "food"}, bare: true, weightless: true, want: slots},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := config(t)
			night := func(bare bool) []model.Fight {
				fs := []model.Fight{adviceBattalion("one", 0, 1), adviceFight("two", 300000, 1)}
				if x.weightless {
					c.Scoring.Night.TrashShare = 0
					fs[0].Boss, fs[0].EncounterID = false, 0
				}
				for i, e := range fs[0].Events {
					if e.SpellID == boulderToss {
						fs[0].Events[i].Amount = model.Some(3500) // the cheaper mistake
					}
				}
				for i := range fs {
					gear := worn(p.ID)
					if bare {
						gear = worn(p.ID, enchantSlots...)
					}
					fs[i].Combatants = []model.Combatant{gear}
				}
				return fs
			}
			had, _, next := adviceFor(t, c, night(x.bare), nil, bags(true, x.lacks...), bags(false))
			fixed := bags(true, x.lacks...)
			if x.fixBags {
				fixed = bags(true)
			}
			has := playerScore(t, score.Score(night(false), nil, []model.PrepReport{fixed, bags(false)}, c), p).Tenths
			gain := has.V - had.V
			if !had.Present || !has.Present || gain < 10 {
				t.Fatalf("control: night %v, fixed %v: it must cost a point", had, has)
			}
			want := fmt.Sprintf("Prepare: %s (−%d.%d points)", x.want, gain/10, gain%10)
			if len(next) == 0 || next[0] != want {
				t.Errorf("next %q, want %q first", next, want)
			}
		})
	}
}
