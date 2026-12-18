package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// F2 (review r2): team charge off with a lone healer. TestSwitchTeamChargeOff's
// fixture without the fbP(5) peer: there is no individual measure either, so
// Output is absent (never 0, never 100), the switch is still named, and
// scoring does not fail.
func TestSwitchTeamChargeOffLoneHealer(t *testing.T) {
	boss := fbBoss(fbBandalar)
	f := fbFight(fbBandalar, fbHit(3200, boss, fbP(1), fbOther, 2000), fbHPAt(3200, fbP(1), 3000), fbHit(5000, boss, fbP(1), fbOther, 2000), fbHPAt(5000, fbP(1), 1000),
		fbHit(7500, boss, fbP(1), fbOther, 1000), fbDied(7510, fbP(1)),
		fbHPAt(20000, fbP(2), 2000), model.Event{TimeMs: fbStart + 20100, Kind: model.Heal, Src: fbP(4), Dst: fbP(2), Amount: model.Some(1500), Overheal: model.Some(0)})
	c := everyHealerConfig(t)
	ds, _, _, err := death.Review(f, f.EndMs+60000, c)
	if err != nil {
		t.Fatal(err)
	}
	c.Scoring.Healer.TeamChargeOff = true
	var ns []model.NightScore
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("score.Score panicked with team charge off and a lone healer: %v", r)
			}
		}()
		ns = score.Score([]model.Fight{f}, ds, nil, c)
	}()
	for _, s := range ns {
		if s.Fights[0].Role == "healer" && s.PlayerID != fbP(4).ID {
			t.Fatalf("fixture moved: a second healer %s", s.PlayerID)
		}
	}
	out := healerOutput(t, ns)
	if out.Tenths.Present {
		t.Fatalf("a lone healer with team charge off has no Output measure, got %v", out.Tenths)
	}
	if out.Evidence.Counts["team_charge_off"] != 1 {
		t.Fatalf("switch not named: %+v", out.Evidence)
	}
}
