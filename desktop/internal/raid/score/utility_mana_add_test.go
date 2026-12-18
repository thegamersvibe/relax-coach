package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D1 (review B1, second opinion #2): Utility can only add on the published
// row. With a measured mana part, the keep-or-drop check must compare the
// complete part set; a Utility that passes the five-part check but lowers
// the six-part score is dropped.
func TestUtilityCanOnlyAddWithMana(t *testing.T) {
	f, a, b, dps := manaFight()
	boss := model.Actor{ID: f.BossUnits[0]}
	// One recovered dry episode: mana scores 100.
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1), castBy(121000, a, majorManaPotion), manaAt(123000, a, 40), manaAt(101000, b, 60))
	// The peer answers the damage.
	h := mt.At(102000).Src(b).Dst(dps).Heal(5000, 0).Build()
	h.InfoUnit, h.HP, h.HPMax = dps.ID, model.Some(8000), model.Some(10000)
	f.Events = append(f.Events, h)
	for i := int64(0); i < 22; i++ {
		at := 103000 + i*2000
		f.Events = append(f.Events, debuffOn(at, boss, dps, rotAura))
		if i < 9 {
			f.Events = append(f.Events, curedBy(at+500, a, dps, 528, rotAura))
		}
	}
	c := manaConfig(t)
	got := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), a)
	if manaPartOf(got).Tenths.Present == false {
		t.Fatalf("the fixture needs a measured mana part: %+v", got.Fights[0].Parts)
	}
	off := c
	off.Scoring.Healer.UtilityOff = []string{"dispels", "mana", "battle_rez"}
	without := playerScore(t, score.Score([]model.Fight{f}, nil, nil, off), a)
	t.Logf("with %v %+v\nwithout %v", got.Fights[0].Tenths, got.Fights[0].Parts, without.Fights[0].Tenths)
	if got.Fights[0].Tenths.V < without.Fights[0].Tenths.V {
		t.Fatalf("Utility lowered the published fight: %v with, %v without", got.Fights[0].Tenths, without.Fights[0].Tenths)
	}
}

func manaPartOf(p model.NightScore) model.Part {
	for _, x := range p.Fights[0].Parts {
		if x.Name == "mana" {
			return x
		}
	}
	return model.Part{}
}
