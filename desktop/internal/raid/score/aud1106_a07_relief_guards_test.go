package score_test

// REVIEW-A07 REQUIRED-1 (COMPILED D26), the reviewer's test. Five guards of
// the off-tank relief waiver (score/measure_mechanics.go reliefView and its
// call site) had no test: removing any one of them left every test in the
// package green. Each case below fails when its guard is removed; the five
// mutants are in test/raid/score/mutants.json.

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA07ReliefGuards(t *testing.T) {
	c := config(t)
	c.Encounters.Encounters = append(c.Encounters.Encounters, cfg.EncounterRule{ID: 7, Name: "Training", Source: "synthetic", ThreatResetSpellIDs: []int64{777}, ThreatResetMs: i64(3000)})
	b := fixture("dps", "tank", "dps", "dps")
	b.ID = "second"
	p, tank := b.Players[0], b.Players[1]
	boss := model.Actor{ID: b.BossUnits[0]}
	markOffTank(t, &b, p.ID)
	swing := func(at int64, target model.Actor) model.Event {
		return mt.At(at).Src(boss).Dst(target).Damage(10, -1).Landed().Build()
	}
	reset := func(at int64, target model.Actor) model.Event {
		return mt.At(at).Src(boss).Dst(target).Spell(777, "Reset").Damage(1, 0).Build()
	}
	hold := func(n int) []model.Event { // n straight swings at the off-tank, the first 1 s after the reset
		var out []model.Event
		for j := range n {
			out = append(out, swing(int64(113000+2000*j), p))
		}
		return out
	}
	join := func(parts ...[]model.Event) []model.Event {
		var out []model.Event
		for _, q := range parts {
			out = append(out, q...)
		}
		return out
	}
	type grade struct {
		episodes int64
		tenths   model.Opt
	}
	measure := func(marked bool, deaths []model.Death, events []model.Event) grade {
		f := b
		f.Events = append(append([]model.Event(nil), b.Events...), events...)
		if !marked {
			f.OffTanks = nil
		}
		n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, c)
		n.Fight(f, deaths)
		m := partOf(t, playerScore(t, n.Result(), p).Fights[0], "mechanics")
		return grade{m.Evidence.Counts["aggro_episodes"], m.Tenths}
	}
	onTank := []model.Event{swing(111000, tank), reset(112000, tank)}
	clean := join(onTank, hold(6))

	miss := mt.At(119000).Src(boss).Dst(p).Miss("ABSORB").Sub(model.SubSwingMissed).Build()
	zero := mt.At(119000).Src(boss).Dst(p).Damage(0, -1).Landed().Build()
	miss.Absorbed, zero.Absorbed = model.Some(10), model.Some(10)

	for _, tc := range []struct {
		name   string
		deaths []model.Death
		events []model.Event
		want   int64 // aggro episodes with the off-tank mark; without it every case is one episode
	}{
		{"a clean six-swing pickup is waived", nil, clean, 0},
		// One stray swing before the reset and one after the hand-back. The
		// hold connects them into one episode; hiding the hold must not turn
		// that into two charges (I3: a swap is never graded worse than no swap).
		{"relief never splits one episode into two", nil,
			join([]model.Event{swing(110500, p)}, onTank, hold(6), []model.Event{swing(125000, tank), swing(127000, p)}), 1},
		// Three landed swings and one full absorb logged as two rows: four rolls, not five.
		{"a full absorb is one roll of the hold", nil,
			join(onTank, hold(3), []model.Event{miss, zero, swing(121000, tank)}), 1},
		{"the reset must land on a tank", nil,
			join([]model.Event{swing(111000, tank), reset(112000, p)}, hold(6)), 1},
		{"a death ends the hold", nil,
			join(onTank, hold(3), []model.Event{mt.At(118000).Dst(p).Died(0).Build(), swing(119000, p), swing(121000, p), swing(123000, p)}), 1},
		{"a lost-boss death keeps the charge", []model.Death{{Player: p, TimeMs: 130000, FightID: b.ID, Cause: model.CauseLostBoss}}, clean, 1},
	} {
		on, off := measure(true, tc.deaths, tc.events), measure(false, tc.deaths, tc.events)
		if off.episodes != 1 || on.episodes != tc.want || !on.tenths.Present || !off.tenths.Present || on.tenths.V < off.tenths.V {
			t.Errorf("%s: marked=%+v unmarked=%+v, want %d episodes marked, 1 unmarked, and marked never below unmarked", tc.name, on, off, tc.want)
		}
	}
}
