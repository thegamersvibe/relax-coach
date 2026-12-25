package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestActiveTimesMatchesActivityMeasure(t *testing.T) {
	f := fixture("dps", "dps")
	c := config(t)
	gcd := int64(700)
	c.Scoring.GCDMs = &gcd
	facts, err := score.ActiveTimes(f, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range score.Score([]model.Fight{f}, nil, nil, c) {
		p := part(t, n, "activity")
		if !p.Tenths.Present || facts[n.PlayerID] != model.Some(700) || facts[n.PlayerID].V != p.Evidence.Counts["active_ms"] {
			t.Fatal("activity fact differs from scored evidence or configured GCD")
		}
	}
}

func TestActiveTimesClockAvailability(t *testing.T) {
	for _, name := range []string{"unknown boss", "zero boss", "pull", "reversed pull"} {
		f := fixture("")
		want := model.Opt{}
		switch name {
		case "unknown boss":
			f.DurationMs = model.Opt{}
		case "zero boss":
			f.DurationMs = model.Some(0)
			want = model.Some(0)
		case "pull":
			f.Boss, f.DurationMs = false, model.Opt{}
			want = model.Some(1500)
		case "reversed pull":
			f.Boss, f.EndMs = false, f.StartMs-1
		}
		got, err := score.ActiveTimes(f, config(t))
		value, present := got[f.Players[0].ID]
		if err != nil || !present || len(got) != 1 || value != want {
			t.Fatalf("%s: facts=%v error=%v", name, got, err)
		}
	}
}

func TestActiveTimesRejectsNonPositiveGCD(t *testing.T) {
	for _, value := range []int64{0, -1} {
		for _, energy := range []bool{false, true} {
			gcd, energyGCD := int64(1500), int64(1000)
			if energy {
				energyGCD = value
			} else {
				gcd = value
			}
			// Hand-built config: no validated snapshot can mask the bad input.
			c := cfg.Config{Scoring: cfg.Scoring{GCDMs: &gcd, GCDEnergyMs: &energyGCD, ActivityCastCapMs: 10000}}
			got, err := score.ActiveTimes(fixture("dps"), c)
			if err == nil || got != nil {
				t.Fatalf("nonpositive GCD accepted: energy=%v value=%d", energy, value)
			}
		}
	}
}

func TestActiveTimesRejectsNegativeBossDuration(t *testing.T) {
	f := fixture("dps")
	f.DurationMs = model.Some(-1)
	got, err := score.ActiveTimes(f, config(t))
	if err != nil || len(got) != 1 || got[f.Players[0].ID].Present {
		t.Fatal("negative duration became measured zero", err)
	}
}

func TestActiveTimesUsesValidatedSnapshot(t *testing.T) {
	t.Parallel()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	c.Scoring.GCDMs = nil // public view cannot change the loaded snapshot
	f := fixture("")
	got, err := score.ActiveTimes(f, *c)
	if err != nil || got[f.Players[0].ID] != model.Some(1500) {
		t.Fatal("measurement did not use the validated snapshot", err)
	}
}
