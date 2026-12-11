package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Boss pulls read outside every run that name an instance instances.json
// does not list open no run; Result.UnlistedInstancePulls counts them, and
// only them. A listed instance's pull opens its run, a pull naming instance
// 0 or difficulty 0 stays outside uncounted, and a return to the instance
// just left within the gap rejoins its run uncounted.
func TestUnlistedInstancePullsCounted(t *testing.T) {
	const hour = int64(3600000)
	pullsOnly := func(inst int64) []model.Event {
		es := []model.Event{outdoorZone(1, 0, 0)}
		es = append(es, instanceBoss(7, 10000, inst, 20)...)
		return append(es, instanceBoss(8, 100000, inst, 20)...)
	}
	enteredThenBack := func(inst, after int64) []model.Event {
		first := instanceBoss(7, 1000, inst, 20)
		out := first[len(first)-1].TimeMs + 100
		es := append([]model.Event{modeltest.At(1).Zone(inst, "Invented Spire", 9).Build()}, first...)
		es = append(es, outdoorZone(out, 0, 0))
		return append(es, instanceBoss(8, out+after, inst, 20)...)
	}
	outdoor := func(inst, difficulty int64) []model.Event {
		es := []model.Event{outdoorZone(1, 0, 0)}
		boss := instanceBoss(9, 10000, inst, 40)
		boss[0].Enc.Difficulty, boss[len(boss)-1].Enc.Difficulty = difficulty, difficulty
		return append(es, boss...)
	}
	for _, tc := range []struct {
		name        string
		es          []model.Event
		runs, pulls int64
	}{
		{"unlisted-raid-pulls-only", pullsOnly(44), 0, 2},
		{"listed-raid-pulls-only", pullsOnly(43), 1, 0},
		{"unlisted-raid-back-after-gap", enteredThenBack(44, 2*hour), 1, 1},
		{"unlisted-raid-back-within-gap", enteredThenBack(44, 60000), 1, 0},
		{"outdoor-boss-unlisted-map", outdoor(1, 1), 0, 1},
		{"outdoor-boss-instance-0", outdoor(0, 1), 0, 0},
		{"outdoor-boss-difficulty-0", outdoor(1, 0), 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, tc.es, mode)
				if int64(len(r.Runs)) != tc.runs || r.UnlistedInstancePulls != tc.pulls {
					t.Fatalf("%s: runs=%d unlisted pulls=%d want %d, %d", mode, len(r.Runs), r.UnlistedInstancePulls, tc.runs, tc.pulls)
				}
			}
		})
	}
}
