package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// onPull is f with p acting on the pull's first millisecond only (acts), and
// dead from died on; 0 leaves him alive.
func onPull(f model.Fight, p model.Actor, acts bool, died int64) model.Fight {
	f.Events = slices.DeleteFunc(slices.Clone(f.Events), func(e model.Event) bool { return e.Src.ID == p.ID })
	if acts {
		f.Events = append(f.Events, castBy(f.StartMs, p, 0))
	}
	if died > 0 {
		f.Events = append(f.Events, mt.At(died).Dst(p).Died(0).Build())
	}
	return f
}

// Scoring 1.12.0: a player who acts and dies on the pull's first millisecond
// keeps the zero he would have got a millisecond later, when his spec has a
// public number on the boss.
func TestDeathOnThePullKeepsZero(t *testing.T) {
	c := shareConfig(t, shareCells)
	healers := shareFight(true, shareRow{"healer", "PRIEST.holy", 26000}, shareRow{"healer", "", 40000}, shareRow{"dps", "", 30000})
	healers.Classes = map[string]string{healers.Players[0].ID: "PRIEST", healers.Players[1].ID: "PRIEST", healers.Players[2].ID: "WARRIOR"}
	healers.Events = append(healers.Events, hurt(100000, healers, healers.Players[2], 5000))
	damage := func(kill bool) model.Fight {
		return shareFight(kill, shareRow{"dps", "ROGUE.combat", 24000}, shareRow{"dps", "WARRIOR.fury", 36000}, shareRow{"dps", "WARRIOR.fury", 36000}, shareRow{"dps", "WARRIOR.fury", 36000})
	}
	for name, f := range map[string]model.Fight{"healer": healers, "damage": damage(true), "damage on a wipe": damage(false)} {
		t.Run(name, func(t *testing.T) {
			p := f.Players[0]
			at := func(died int64) (model.Part, model.NightScore) {
				n := playerScore(t, shareNight(model.RunRaid, onPull(f, p, true, died), c), p)
				return part(t, n, "activity"), n
			}
			first, n0 := at(f.StartMs)
			later, n1 := at(f.StartMs + 1)
			if later.Tenths != model.Some(0) {
				t.Fatalf("fixture: a millisecond of life gives %+v", later)
			}
			if first.Tenths != model.Some(0) || first.Coverage != later.Coverage || first.Evidence.Counts["alive_ms"] != 0 || first.Evidence.Counts["baseline_players"] != later.Evidence.Counts["baseline_players"] {
				t.Fatalf("dead on the pull: %+v\nwant the zero of a millisecond later: %+v", first, later)
			}
			// (A damage dealer's Output against our own raid still leaves a
			// player with no life out: TestZeroAliveHasNoRelativeOrHealerOutput.)
			if name == "healer" && n0.Tenths != n1.Tenths {
				t.Fatalf("night %v dead on the pull, %v a millisecond later", n0.Tenths, n1.Tenths)
			}
			// Nobody saw him act: no zero for him.
			if p := shareParts(t, onPull(f, p, false, f.StartMs), c)[0]; p.Tenths.Present {
				t.Fatalf("never acted, still scored: %+v", p)
			}
			// Nor does a buff of his that falls off show him acting.
			fades := onPull(f, p, false, f.StartMs)
			fades.Events = append([]model.Event{mt.At(f.StartMs).Src(p).Dst(p).Spell(900100, "Buff").Aura(model.AuraRemoved, "BUFF").Build()}, fades.Events...)
			if p := shareParts(t, fades, c)[0]; p.Tenths.Present {
				t.Fatalf("only a buff fell off, still scored: %+v", p)
			}
		})
	}
	// He is nobody's comparison: the others' level leaves him out.
	wipe := damage(false)
	parts := shareParts(t, onPull(wipe, wipe.Players[0], true, wipe.StartMs), c)
	if n := parts[1].Evidence.Counts["baseline_players"]; n != 3 {
		t.Fatalf("level over %d players, want the 3 who lived", n)
	}
	// Nor is a living player nobody saw act.
	parts = shareParts(t, onPull(wipe, wipe.Players[0], false, 0), c)
	if n := parts[1].Evidence.Counts["baseline_players"]; n != 3 {
		t.Fatalf("level over %d players, want the 3 who acted", n)
	}
}
