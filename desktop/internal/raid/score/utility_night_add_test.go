package score_test

import (
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// R1 (1.10.5 round 2): "Utility can only add" holds for everything a healer
// is shown and ranked by, not only the fight score. Utility on (any switch
// set) is compared with Utility fully off.

func utilityFullyOff(c cfg.Config) cfg.Config {
	off := c
	off.Scoring.Healer.UtilityOff = []string{"dispels", "mana", "battle_rez"}
	return off
}

// utilityOnlyAdds returns every way the on night breaks the R1 rule against
// the off night for the healers in roster.
func utilityOnlyAdds(on, off []model.NightScore, roster ...model.Actor) []string {
	byID := func(ns []model.NightScore, id string) (model.NightScore, bool) {
		for _, n := range ns {
			if n.PlayerID == id {
				return n, true
			}
		}
		return model.NightScore{}, false
	}
	var bad []string
	for _, h := range roster {
		x, okOn := byID(on, h.ID)
		y, okOff := byID(off, h.ID)
		if okOn != okOff {
			bad = append(bad, h.ID+": night present on/off differs")
			continue
		}
		if !okOn {
			continue
		}
		if len(x.Fights) != len(y.Fights) {
			bad = append(bad, h.ID+": fight rows differ")
			continue
		}
		for i := range x.Fights {
			a, b := x.Fights[i], y.Fights[i]
			id := h.ID + " fight " + a.FightID
			if a.Tenths.Present != b.Tenths.Present {
				bad = append(bad, fmt.Sprintf("%s scored on/off %v/%v", id, a.Tenths.Present, b.Tenths.Present))
			} else if a.Tenths.Present && a.Tenths.V < b.Tenths.V {
				bad = append(bad, fmt.Sprintf("%s score on/off %d/%d", id, a.Tenths.V, b.Tenths.V))
			}
			if a.Coverage != b.Coverage {
				bad = append(bad, fmt.Sprintf("%s coverage on/off %d/%d", id, a.Coverage, b.Coverage))
			}
			if a.UnrankedReason != b.UnrankedReason {
				bad = append(bad, fmt.Sprintf("%s unranked reason on/off %q/%q", id, a.UnrankedReason, b.UnrankedReason))
			}
		}
		if x.Tenths.Present != y.Tenths.Present {
			bad = append(bad, fmt.Sprintf("%s night scored on/off %v/%v", h.ID, x.Tenths.Present, y.Tenths.Present))
		} else if x.Tenths.Present && x.Tenths.V < y.Tenths.V {
			bad = append(bad, fmt.Sprintf("%s night score on/off %d/%d", h.ID, x.Tenths.V, y.Tenths.V))
		}
		if x.Coverage != y.Coverage {
			bad = append(bad, fmt.Sprintf("%s night coverage on/off %d/%d", h.ID, x.Coverage, y.Coverage))
		}
		provisional := func(n model.NightScore) bool { return n.Tenths.Present && !n.Rank.Present }
		if provisional(x) != provisional(y) {
			bad = append(bad, fmt.Sprintf("%s provisional on/off %v/%v", h.ID, provisional(x), provisional(y)))
		}
		if y.Rank.Present && !x.Rank.Present {
			bad = append(bad, fmt.Sprintf("%s ranked off (%d) but unranked on", h.ID, y.Rank.V))
		}
	}
	return bad
}

// dispelPull is a manaFight where the boss puts n rot applications on the
// dps and healer cure removes the first k of them.
func dispelPull(id string, n, k int, healer model.Actor) model.Fight {
	f, _, _, d := manaFight()
	f.ID = id
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := 0; i < n; i++ {
		at := int64(103000 + i*1600)
		f.Events = append(f.Events, debuffOn(at, boss, d, rotAura))
		if i < k {
			f.Events = append(f.Events, curedBy(at+500, healer, d, 528, rotAura))
		}
	}
	return f
}

// The review's repro A: Utility lifts the fight 88.3 → 88.4 but, before the
// fix, cut its coverage 82 → 75 and the night 74.9 → 74.4.
func TestUtilityNeverLowersNightScore(t *testing.T) {
	c := manaConfig(t)
	_, a, b, d := manaFight()
	first := dispelPull("first", 9, 4, a)
	first.Events = append(first.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
	second, _, _, _ := manaFight()
	second.ID = "second"
	second.Events = append(second.Events, mt.At(102000).Src(b).Dst(d).Heal(5000, 0).Build(), manaAt(120000, a, 1))
	fs := []model.Fight{first, second}
	on, off := score.Score(fs, nil, nil, c), score.Score(fs, nil, nil, utilityFullyOff(c))
	x, y := playerScore(t, on, a), playerScore(t, off, a)
	if y.Tenths != model.Some(749) || y.Fights[0].Coverage != 82 || y.Fights[0].Tenths != model.Some(883) {
		t.Fatalf("fixture moved: off night %v, fight %v at %d", y.Tenths, y.Fights[0].Tenths, y.Fights[0].Coverage)
	}
	if x.Fights[0].Tenths != model.Some(884) {
		t.Fatalf("Utility no longer lifts the fight: on %v", x.Fights[0].Tenths)
	}
	if bad := utilityOnlyAdds(on, off, a, b); len(bad) > 0 {
		t.Fatalf("Utility lowered what the healer is shown: %v", bad)
	}
	// The lifted fight keeps its night weight, so the night rises with it.
	if x.Tenths != model.Some(750) || x.Coverage != y.Coverage {
		t.Fatalf("night on %v at %d, want 75.0 at %d", x.Tenths, x.Coverage, y.Coverage)
	}
}

// The review's repro B: three dry pulls with two dispels of six each plus a
// partial pull. Before the fix Utility cut night coverage 60 → 56 and the
// healer fell from rank 2 to unranked.
func TestUtilityNeverCostsTheRank(t *testing.T) {
	c := manaConfig(t)
	_, a, b, d := manaFight()
	var fs []model.Fight
	for _, id := range []string{"h", "j", "k"} {
		f := dispelPull(id, 6, 2, a)
		f.Events = append(f.Events, mt.At(102000).Src(b).Dst(d).Heal(5000, 0).Build(), manaAt(120000, a, 1))
		fs = append(fs, f)
	}
	good, _, _, _ := manaFight()
	good.ID, good.Partial = "good", true
	good.Events = append(good.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
	fs = append(fs, good)
	on, off := score.Score(fs, nil, nil, c), score.Score(fs, nil, nil, utilityFullyOff(c))
	x, y := playerScore(t, on, a), playerScore(t, off, a)
	if y.Rank != model.Some(2) || y.Coverage != 60 {
		t.Fatalf("fixture moved: off rank %v at %d", y.Rank, y.Coverage)
	}
	if bad := utilityOnlyAdds(on, off, a, b); len(bad) > 0 {
		t.Fatalf("Utility cost the healer: %v", bad)
	}
	if x.Rank != model.Some(2) || x.Coverage != 60 {
		t.Fatalf("on rank %v at %d, want 2 at 60", x.Rank, x.Coverage)
	}
}

// Utility counts only on a fight that has a score without it: on a fight
// left unscored by coverage, the published Utility part is not counted.
func TestUtilityNotCountedWithoutAScore(t *testing.T) {
	c := manaConfig(t)
	c.Scoring.Confidence.ProvisionalMinCoverage = 1 // no healer fight reaches it
	_, a, b, d := manaFight()
	f := dispelPull("only", 9, 9, a)
	f.Events = append(f.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
	on, off := score.Score([]model.Fight{f}, nil, nil, c), score.Score([]model.Fight{f}, nil, nil, utilityFullyOff(c))
	x, y := playerScore(t, on, a), playerScore(t, off, a)
	if y.Fights[0].Tenths.Present {
		t.Fatalf("fixture moved: the fight is scored without Utility (%v)", y.Fights[0].Tenths)
	}
	for _, p := range x.Fights[0].Parts {
		if p.Name == "utility" && p.Tenths.Present {
			t.Fatalf("Utility counted on a fight with no score without it: %+v", p)
		}
	}
	if bad := utilityOnlyAdds(on, off, a, b); len(bad) > 0 {
		t.Fatalf("Utility changed the unscored fight: %v", bad)
	}
}

// Property, from the round-2 probe (TestAx): every split of n rot
// applications into k cures, in a one-dispel-pull night and in a three-pull
// night with a partial pull, keeps the whole R1 rule for both healers.
func TestUtilityOnlyAddsProperty(t *testing.T) {
	t.Parallel()
	c := manaConfig(t)
	off := utilityFullyOff(c)
	_, a, b, d := manaFight()
	var cases, lifted atomic.Int64
	// The group returns when every fight size is done.
	t.Run("sizes", func(t *testing.T) {
		for n := 3; n <= 34; n++ {
			t.Run(fmt.Sprint(n), func(t *testing.T) {
				t.Parallel()
				for k := 0; k <= n; k++ {
					// layout 1: the dispel pull is A's healing pull; a second pull has A dry
					one := dispelPull("one", n, k, a)
					one.Events = append(one.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
					dry, _, _, _ := manaFight()
					dry.ID = "dry"
					dry.Events = append(dry.Events, mt.At(102000).Src(b).Dst(d).Heal(5000, 0).Build(), manaAt(120000, a, 1))
					// layout 2: three dry dispel pulls and a partial pull
					var three []model.Fight
					for _, id := range []string{"h", "j", "k"} {
						f := dispelPull(id, n, k, a)
						f.Events = append(f.Events, mt.At(102000).Src(b).Dst(d).Heal(5000, 0).Build(), manaAt(120000, a, 1))
						three = append(three, f)
					}
					good, _, _, _ := manaFight()
					good.ID, good.Partial = "good", true
					good.Events = append(good.Events, mt.At(102000).Src(a).Dst(d).Heal(5000, 0).Build())
					three = append(three, good)
					for li, fs := range [][]model.Fight{{one, dry}, three} {
						on, offN := score.Score(fs, nil, nil, c), score.Score(fs, nil, nil, off)
						cases.Add(1)
						if bad := utilityOnlyAdds(on, offN, a, b); len(bad) > 0 {
							t.Fatalf("layout %d n=%d k=%d: %v", li+1, n, k, bad)
						}
						if playerScore(t, on, a).Fights[0].Tenths.V > playerScore(t, offN, a).Fights[0].Tenths.V {
							lifted.Add(1)
						}
					}
				}
			})
		}
	})
	if lifted.Load() == 0 {
		t.Fatalf("no case lets Utility lift a fight (%d cases): the property is vacuous", cases.Load())
	}
	t.Logf("%d cases, Utility lifted the first fight in %d", cases.Load(), lifted.Load())
}
