package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Open-world zones in newer logs carry their map id (a non-zero instance id)
// with difficulty 0; older logs write instance 0. Both are outside.
var outdoorZones = []struct {
	name       string
	id         int64
	difficulty int64
}{
	{"legacy-map-0", 0, 0},
	{"map-1", 1, 0},
	{"invented-map-9", 9, 0},
}

func raidZone(ms int64) model.Event {
	return modeltest.At(ms).Zone(43, "Invented Spire", 9).Build()
}

func outdoorZone(ms, id, difficulty int64) model.Event {
	return modeltest.At(ms).Zone(id, "Invented Slopes", difficulty).Build()
}

// A graveyard run: wipe, released outside, back inside 30 s later, next pull.
// One run holding both pulls, each closed at its own end; nothing outside
// enters a fight.
func TestOutdoorExitRejoinsSameInstance(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			out := first[len(first)-1].TimeMs + 100
			back := out + 30000
			second := instanceBoss(8, back+1, 43, 20)
			es := append([]model.Event{raidZone(1)}, first...)
			es = append(es, outdoorZone(out, z.id, z.difficulty), hit(out+1), hit(out+2))
			es = append(es, raidZone(back))
			es = append(es, second...)
			r := only(t, build(t, es, params()))
			if r.InstanceID != 43 || r.Kind != model.RunRaid || len(r.Fights) != 2 || r.StartMs != first[0].TimeMs || r.EndMs != second[len(second)-1].TimeMs {
				t.Fatalf("instance=%d kind=%v fights=%d start=%d end=%d", r.InstanceID, r.Kind, len(r.Fights), r.StartMs, r.EndMs)
			}
			for i, want := range [][]model.Event{first, second} {
				if r.Fights[i].Partial || !reflect.DeepEqual(r.Fights[i].Events, want) {
					t.Fatalf("fight %d crossed the exit or admitted outside events", i)
				}
			}
			continuous := only(t, build(t, append(append([]model.Event{raidZone(1)}, first...), second...), params()))
			if r.NightID != continuous.NightID {
				t.Fatal("the outdoor return changed the night identity")
			}
		})
	}
}

// Controls: an expired outdoor return, a different instance, and repeated
// outdoor zones that must not restart the re-entry clock.
func TestOutdoorExitBoundaries(t *testing.T) {
	gap := params().ReentryGapMs
	for _, z := range outdoorZones {
		for _, tc := range []struct {
			name    string
			back    int64 // after the first exit
			inst    int64
			repeats bool
			runs    int
		}{
			{"just-below-gap", gap - 1, 43, false, 1},
			{"at-gap", gap, 43, false, 2},
			{"repeats-below-gap", gap - 1, 43, true, 1},
			{"repeats-at-gap", gap, 43, true, 2},
			{"other-instance", 30000, 44, false, 2},
		} {
			t.Run(z.name+"/"+tc.name, func(t *testing.T) {
				first := instanceBoss(7, 1000, 43, 20)
				out := first[len(first)-1].TimeMs + 100
				back := out + tc.back
				es := append([]model.Event{raidZone(1)}, first...)
				es = append(es, outdoorZone(out, z.id, z.difficulty))
				if tc.repeats {
					// Other outdoor maps and the legacy zero, late in the gap.
					es = append(es, outdoorZone(back-2, 1, 0), outdoorZone(back-1, 0, 0), outdoorZone(back-1, 9, 0))
				}
				es = append(es, modeltest.At(back).Zone(tc.inst, "Invented Spire", 9).Build())
				es = append(es, instanceBoss(8, back+1, tc.inst, 20)...)
				r := build(t, es, params())
				if len(r.Runs) != tc.runs {
					t.Fatalf("runs=%d want=%d", len(r.Runs), tc.runs)
				}
				if tc.runs == 2 && (r.Runs[0].EndMs != out || r.Runs[0].Partial || r.Runs[1].StartMs != back+1 || r.Runs[1].InstanceID != tc.inst) {
					t.Fatalf("end=%d want %d; second start=%d instance=%d", r.Runs[0].EndMs, out, r.Runs[1].StartMs, r.Runs[1].InstanceID)
				}
			})
		}
	}
}

// Outside a run the open world is read as before: a header-started outdoor
// map is collected as its own run, a legacy zero is not.
func TestOutdoorZoneOutsideRunUnchanged(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			es := []model.Event{outdoorZone(1, z.id, z.difficulty), hit(10), hit(20)}
			r := build(t, es, params())
			want := 1
			if z.id == 0 {
				want = 0
			}
			if len(r.Runs) != want || want == 1 && r.Runs[0].InstanceID != z.id {
				t.Fatalf("runs=%d want=%d", len(r.Runs), want)
			}
		})
	}
}

// After leaving an instance for the open world, outdoor lines stay outside
// until the next instance, also past the re-entry gap.
func TestOutdoorStaysOutsideAfterExit(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			out := first[len(first)-1].TimeMs + 100
			later := out + 3*params().ReentryGapMs
			es := append([]model.Event{raidZone(1)}, first...)
			es = append(es, outdoorZone(out, z.id, z.difficulty), outdoorZone(later, 1, 0), hit(later+1), hit(later+2))
			es = append(es, instanceBoss(9, later+10, 0, 40)...)
			r := only(t, build(t, es, params()))
			if r.EndMs != out || len(r.Fights) != 1 {
				t.Fatalf("end=%d want %d fights=%d", r.EndMs, out, len(r.Fights))
			}
		})
	}
}

// One night as newer logs write it: graveyard runs through the open-world
// map (1, difficulty 0) and the legacy zero, and a /reload header, each back
// into the same instance within the gap. One run with every pull.
func TestOutdoorMixedExitsOneNight(t *testing.T) {
	es := []model.Event{headerAt(0, headerRaw), raidZone(1)}
	var pulls [][]model.Event
	at := int64(1000)
	for i, exit := range []func(ms int64) []model.Event{
		func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 1, 0), outdoorZone(ms+5000, 1, 0)} },
		func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 0, 0)} },
		func(ms int64) []model.Event { return []model.Event{headerAt(ms, headerRaw)} },
		func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 1, 0), outdoorZone(ms+1000, 0, 0)} },
	} {
		pull := instanceBoss(int64(7+i), at, 43, 20)
		pulls = append(pulls, pull)
		es = append(es, pull...)
		out := pull[len(pull)-1].TimeMs + 100
		es = append(es, exit(out)...)
		at = out + 30000
		es = append(es, raidZone(at))
		at++
	}
	last := instanceBoss(11, at, 43, 20)
	pulls = append(pulls, last)
	es = append(es, last...)
	r := only(t, build(t, es, params()))
	if r.InstanceID != 43 || r.Kind != model.RunRaid || len(r.Fights) != len(pulls) || r.EndMs != last[len(last)-1].TimeMs {
		t.Fatalf("instance=%d kind=%v fights=%d end=%d", r.InstanceID, r.Kind, len(r.Fights), r.EndMs)
	}
	for i, want := range pulls {
		if r.Fights[i].Partial || !reflect.DeepEqual(r.Fights[i].Events, want) {
			t.Fatalf("fight %d crossed an exit", i)
		}
	}
}
