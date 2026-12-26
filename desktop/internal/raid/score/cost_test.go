package score_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// costNight scores a raid night and returns it, scored.
func costNight(fs []model.Fight, c cfg.Config, melee bool) (*score.Night, []model.NightScore) {
	n := score.NewNight(model.RunRaid, fs, nil, c)
	n.IncludeMeleeCells(melee)
	for _, f := range fs {
		n.Fight(f, nil)
	}
	return n, n.Result()
}

// Taking nothing out costs nothing, for every scored player and every way a
// night is put together (plan case 5).
func TestCostOfNothingIsZero(t *testing.T) {
	trash := adviceFight("trash", 900000, 1, adviceWaterHits()...)
	trash.Boss, trash.EncounterID = false, 0
	raid := []model.Fight{adviceBattalion("kill", 0, 1), adviceBattalion("wipe", 300000, 0), adviceFight("other", 600000, 1, adviceWaterHits()...), trash}
	offTank := []model.Fight{adviceBattalion("kill", 0, 1), adviceBattalion("wipe", 300000, 0), adviceBattalion("wipe2", 600000, 0)}
	markOffTank(t, &offTank[1], fbP(1).ID)
	switched := []model.Fight{adviceBattalion("kill", 0, 1), adviceFight("two", 300000, 1), adviceFight("three", 600000, 1, adviceWaterHits()...)}
	switched[0].Roles[fbP(3).ID] = "healer"
	// A damage dealer's pull does not count in a healer's night.
	healed := []model.Fight{adviceBattalion("kill", 0, 1), adviceFight("two", 300000, 1), adviceFight("three", 600000, 1)}
	healed[1].Roles[fbP(1).ID], healed[2].Roles[fbP(1).ID] = "healer", "healer"
	kills := config(t)
	kills.Scoring.Night.KillsOnly = true
	kills.Scoring.Night.TrashShare, kills.Scoring.Night.WipeWeight, kills.Scoring.Night.FarmWipeWeight = 0, 0, 0
	// A boss pull with an unknown outcome weighs as much as a kill, and this
	// one has no mistakes, so it would raise the score: only the rule itself
	// keeps it out.
	unknown := adviceFight("unknown", 1200000, 1)
	unknown.Success = model.Opt{}
	for _, x := range []struct {
		name  string
		fs    []model.Fight
		c     cfg.Config
		melee bool
	}{
		{"raid with trash", raid, noRescueConfig(t), false},
		{"off-tank", offTank, config(t), false},
		{"tank who also healed", switched, config(t), false},
		{"healer who dealt damage on one pull", healed, config(t), false},
		{"kills only", append(slices.Clone(raid), unknown), kills, false},
		{"tank survival", []model.Fight{w3Pull("a", 12, 8, 2), w3Pull("b", 0, 0, 0), w3Pull("c", 3, 17, 6)}, w3Config(t), true},
	} {
		t.Run(x.name, func(t *testing.T) {
			n, out := costNight(x.fs, x.c, x.melee)
			scored := 0
			for _, p := range out {
				got := n.Cost(p.PlayerID, score.Mistake{})
				if !p.Tenths.Present {
					if got.Present {
						t.Errorf("%s has no night score but a cost %d", p.PlayerID, got.V)
					}
					continue
				}
				scored++
				if got != model.Some(0) {
					t.Errorf("%s (%v): cost of nothing %v, want 0", p.PlayerID, p.Tenths, got)
				}
			}
			if scored == 0 {
				t.Fatal("nobody scored")
			}
		})
	}
}

// Before Result, and for a stranger, there is no cost.
func TestCostNeedsAResult(t *testing.T) {
	f := adviceBattalion("kill", 0, 1)
	n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, config(t))
	n.Fight(f, nil)
	if got := n.Cost(fbP(1).ID, score.Mistake{}); got.Present {
		t.Errorf("before Result: %v", got)
	}
	n.Result()
	if got := n.Cost("Player-999-FFFFFFFF", score.Mistake{}); got.Present {
		t.Errorf("a stranger: %v", got)
	}
}

// without is the night with the matching events left out of the log.
func without(fs []model.Fight, drop func(model.Event) bool) []model.Fight {
	out := slices.Clone(fs)
	for i := range out {
		out[i].Events = slices.DeleteFunc(slices.Clone(out[i].Events), drop)
	}
	return out
}

// The cost of a mistake is what a full re-score of the log without its events
// gives (plan case 6).
func TestCostEqualsARescoreWithoutTheHits(t *testing.T) {
	spell := func(ids ...int64) func(model.Event) bool {
		return func(e model.Event) bool {
			return e.Kind == model.Damage && e.Dst.ID == fbP(1).ID && slices.Contains(ids, e.SpellID)
		}
	}
	battalion := func(wipes int) []model.Fight {
		fs := []model.Fight{adviceBattalion("kill", 0, 1)}
		for i := 1; i <= wipes; i++ {
			fs = append(fs, adviceBattalion(fmt.Sprintf("wipe%d", i), int64(i)*300000, 0))
		}
		return fs
	}
	half := officerConfig(t, `{"enabled":true,"abilities":[{"encounterId":3339,"spellId":1291088,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	splash := adviceFight("kill", 0, 1,
		fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(9000, fbP(1), fbP(2), fbMiasma, 361), fbHit(11000, fbP(1), fbP(5), fbMiasma, 361))
	for _, x := range []struct {
		name string
		fs   []model.Fight
		c    cfg.Config
		m    score.Mistake
		drop func(model.Event) bool
	}{
		{"a spell on the kill", battalion(1), config(t), score.Mistake{Spells: []int64{1291088}}, spell(1291088)},
		{"a spell on one farm wipe", battalion(1), config(t), score.Mistake{Spells: []int64{1313148}}, spell(1313148)},
		{"a spell on six farm wipes", battalion(6), config(t), score.Mistake{Spells: []int64{1313148}}, spell(1313148)},
		{"two spells", battalion(6), config(t), score.Mistake{Spells: []int64{1313148, 1291088}}, spell(1313148, 1291088)},
		{"an officer weight of 0.5", battalion(1), half, score.Mistake{Spells: []int64{1291088}}, spell(1291088)},
		{"carrier splash", []model.Fight{splash}, withRetiredGharalis(t, noRescueConfig(t)), score.Mistake{Splash: true},
			func(e model.Event) bool { return e.SpellID == fbMiasma }},
	} {
		t.Run(x.name, func(t *testing.T) {
			n, out := costNight(x.fs, x.c, false)
			_, clean := costNight(without(x.fs, x.drop), x.c, false)
			had, has := playerScore(t, out, fbP(1)).Tenths, playerScore(t, clean, fbP(1)).Tenths
			got := n.Cost(fbP(1).ID, x.m)
			if !had.Present || !has.Present || has.V <= had.V {
				t.Fatalf("control: night %v, without the hits %v: the mistake must cost something", had, has)
			}
			if got != model.Some(has.V-had.V) {
				t.Errorf("cost %v, a re-score gives %d (%d to %d)", got, has.V-had.V, had.V, has.V)
			}
		})
	}
}
