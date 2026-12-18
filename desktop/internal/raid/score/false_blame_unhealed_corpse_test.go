package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// buiden's round-2 review (acbb67f, 14 Dec): with corpse damage out of the
// avoidable death rule, the unhealed rule must not measure from a hit taken
// while dead either, nor read a corpse-time health sample. Shipped rules,
// death.Review + score.Score, P1 DPS, P4 healer.

// fbReview returns the reviewed deaths of P1 and player n's part by name.
func fbReview(t *testing.T, f model.Fight, n int, part string) ([]model.Death, model.Part) {
	t.Helper()
	c := everyHealerConfig(t)
	ds, _, _, err := death.Review(f, f.EndMs+60000, c)
	if err != nil {
		t.Fatal(err)
	}
	var victim []model.Death
	for _, d := range ds {
		if d.Player.ID == fbP(1).ID {
			victim = append(victim, d)
		}
	}
	for _, ns := range score.Score([]model.Fight{f}, ds, nil, c) {
		if ns.PlayerID != fbP(n).ID {
			continue
		}
		for _, fs := range ns.Fights {
			for _, p := range fs.Parts {
				if p.Name == part {
					return victim, p
				}
			}
		}
	}
	t.Fatalf("P%d %s part absent", n, part)
	return nil, model.Part{}
}

// fbHealerWant asserts P4's unhealed_deaths and output tenths, and P1's
// owned_deaths.
func fbHealerWant(t *testing.T, f model.Fight, unhealed, tenths, owned int64) []model.Death {
	t.Helper()
	ds, out := fbReview(t, f, 4, "output")
	if got := out.Evidence.Counts["unhealed_deaths"]; got != unhealed {
		t.Errorf("P4 unhealed_deaths=%d, want %d", got, unhealed)
	}
	if out.Tenths != model.Some(tenths) {
		t.Errorf("P4 output tenths=%v, want %d", out.Tenths, tenths)
	}
	fbWant(t, fbCounts(t, f, 1, true), "owned_deaths", owned)
	return ds
}

// 1. buiden's Bandalar repro: a Wild Slash hit on the corpse at 3000, a
// resurrection at 7100 and 410 ms alive. The only live damage lands 10 ms
// before the death, so there is no unhealed stretch: no healer death, and P4
// keeps the output of the same fight without the corpse hit.
func TestFalseBlameCorpseHitStartsNoUnhealedRun(t *testing.T) {
	boss := fbBoss(fbBandalar)
	live := []model.Event{fbRez(7100, fbP(1)), fbHPAt(7200, fbP(1), 300), fbHit(7500, boss, fbP(1), fbOther, 300), fbHPAt(7500, fbP(1), 0), fbDied(7510, fbP(1))}
	control := fbFight(fbBandalar, append([]model.Event{fbDied(2000, fbP(1))}, live...)...)
	fbHealerWant(t, control, 0, 1000, 0)
	f := fbFight(fbBandalar, append([]model.Event{fbDied(2000, fbP(1)), fbHit(3000, boss, fbP(1), fbWildSlash, 900)}, live...)...)
	for _, d := range fbHealerWant(t, f, 0, 1000, 0) {
		if d.Cause == model.CauseUnhealed {
			t.Errorf("death at %d: unhealed over time from a corpse hit", d.TimeMs)
		}
	}
}

// 2. qa-deep's never-accepted resurrection with no live damage: the samples
// after the RESURRECT line read 0, so he stays a corpse to his next death
// (cfg.Revivals). The corpse Slash starts no unhealed run.
func TestFalseBlameNeverAcceptedRezStartsNoUnhealedRun(t *testing.T) {
	boss := fbBoss(fbBandalar)
	tail := []model.Event{fbRez(4000, fbP(1)), fbHPAt(4100, fbP(1), 0), fbHPAt(7000, fbP(1), 0), fbDied(7510, fbP(1))}
	control := fbFight(fbBandalar, append([]model.Event{fbDied(2000, fbP(1))}, tail...)...)
	fbHealerWant(t, control, 0, 1000, 0)
	f := fbFight(fbBandalar, append([]model.Event{fbDied(2000, fbP(1)), fbHit(3000, boss, fbP(1), fbWildSlash, 900)}, tail...)...)
	for _, d := range fbHealerWant(t, f, 0, 1000, 0) {
		if d.Cause == model.CauseUnhealed {
			t.Errorf("death at %d: unhealed over time on a corpse", d.TimeMs)
		}
	}
}

// 3. Control: after a real revival (positive sample) a genuinely long
// unhealed stretch is still the healers' death, with or without a corpse hit
// before the resurrection.
func TestFalseBlameRealRevivalLongUnhealedStillCharged(t *testing.T) {
	boss := fbBoss(fbBandalar)
	live := []model.Event{fbRez(2900, fbP(1)), fbHPAt(3000, fbP(1), 5000), fbHit(3200, boss, fbP(1), fbOther, 2000), fbHPAt(3200, fbP(1), 3000),
		fbHit(5000, boss, fbP(1), fbOther, 2000), fbHPAt(5000, fbP(1), 1000), fbHit(7500, boss, fbP(1), fbOther, 1000), fbDied(7510, fbP(1))}
	for _, tc := range []struct {
		name string
		ev   []model.Event
	}{
		{"no_corpse_hit", append([]model.Event{fbDied(2000, fbP(1))}, live...)},
		{"corpse_hit_before_the_rez", append([]model.Event{fbDied(2000, fbP(1)), fbHit(2500, boss, fbP(1), fbWildSlash, 900)}, live...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ds := fbHealerWant(t, fbFight(fbBandalar, tc.ev...), 1, 0, 0)
			if n := len(ds); n != 2 || ds[1].Cause != model.CauseUnhealed || ds[1].Confidence != "high" {
				t.Errorf("deaths=%d %+v, want the second unhealed, high", n, ds)
			}
		})
	}
}

// 4. A health sample on the corpse (before the revival) is no evidence about
// the live stretch: with it left out one live sample remains, below
// min_health_samples=2, so the stretch of 3 is low confidence and stays
// unresolved (suggested unhealed): P4 keeps output 1000. A 0 HP corpse
// sample must not lift it to a high-confidence healer death.
func TestFalseBlameCorpseSampleIsNoHealthEvidence(t *testing.T) {
	boss := fbBoss(fbBandalar)
	f := fbFight(fbBandalar, fbDied(2000, fbP(1)), fbHPAt(2500, fbP(1), 0), fbRez(2900, fbP(1)), fbHPAt(3000, fbP(1), 5000),
		fbHit(3200, boss, fbP(1), fbOther, 2000), fbHit(5000, boss, fbP(1), fbOther, 2000), fbHit(7500, boss, fbP(1), fbOther, 1000), fbDied(7510, fbP(1)))
	ds := fbHealerWant(t, f, 0, 1000, 0)
	if n := len(ds); n != 2 || ds[1].Cause != death.Unresolved || ds[1].SuggestedCause != model.CauseUnhealed {
		t.Errorf("deaths=%d %+v, want the second unresolved, suggested unhealed", n, ds)
	}
}
