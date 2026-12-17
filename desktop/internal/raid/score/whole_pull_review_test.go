package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Whole-pull output (scoring 1.8.0, E2 review): a peer who was never alive in
// the pull stays out of the role median even when he acted, so his zero
// damage cannot pull the median down. Live peers 6000, 3000 and 6000 give a
// median of 6000 over 3 players; counting the dead peer would give 4500
// over 4.
func TestWholePullOutputPeersMustBeAlive(t *testing.T) {
	f := fixture("dps", "dps", "dps", "dps")
	dead := f.Players[2]
	var events []model.Event
	for _, e := range f.Events {
		if e.Kind == model.Damage && e.Src.ID == dead.ID {
			continue
		}
		if e.Kind == model.Damage && e.Src.ID == f.Players[1].ID {
			e.Amount = model.Some(3000)
		}
		events = append(events, e)
	}
	// His cast is a tick (1.10.4: a cast would prove life); he stays observed.
	f.Events = append(corpseTicks(events, dead), model.Event{TimeMs: f.StartMs, Kind: model.UnitDied, DiedFlag: model.Some(0), Dst: dead})
	ns := score.Score([]model.Fight{f}, nil, nil, config(t))
	for _, n := range ns {
		if n.PlayerID != f.Players[0].ID {
			continue
		}
		p := part(t, n, "output")
		if got := p.Evidence.Counts["baseline_players"]; got != 3 {
			t.Fatalf("baseline players %d, want 3 (the dead peer stays out): %+v", got, p.Evidence.Counts)
		}
		if p.Evidence.Counts["baseline_damage_num"] != 1 || p.Evidence.Counts["baseline_damage_den"] != 10 {
			t.Fatalf("baseline %d/%d, want 1/10 per ms", p.Evidence.Counts["baseline_damage_num"], p.Evidence.Counts["baseline_damage_den"])
		}
		return
	}
	t.Fatal("first player not scored")
}

// A pull with no length is never scored, even when everyone acted at its
// first millisecond: whole-pull rates divide by the pull's length.
func TestZeroLengthPullIsNotScored(t *testing.T) {
	f := fixture("dps", "dps", "dps")
	f.DurationMs = model.Some(0)
	f.EndMs = f.StartMs
	for i := range f.Events {
		f.Events[i].TimeMs = f.StartMs
	}
	for _, n := range score.Score([]model.Fight{f}, nil, nil, config(t)) {
		for _, fs := range n.Fights {
			if fs.Tenths.Present {
				t.Fatalf("zero-length pull scored: %+v", fs)
			}
			for _, p := range fs.Parts {
				if p.Tenths.Present || p.Evidence.Counts != nil {
					t.Fatalf("zero-length pull built part %s: %+v", p.Name, p)
				}
			}
		}
	}
}
