package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A log that starts inside an instance has no zone line: the run's instance
// comes from its first ENCOUNTER_START. Such a run is still an instance run,
// so every open-world exit pauses it like a zone-known run, and a return
// within ReentryGapMs continues it. Three pulls, two graveyard trips.
func TestInferredInstanceRunRejoinsAfterEveryOutdoorExit(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			out1 := first[len(first)-1].TimeMs + 100
			second := instanceBoss(8, out1+31000, 43, 20)
			out2 := second[len(second)-1].TimeMs + 100
			third := instanceBoss(9, out2+31000, 43, 20)
			es := append([]model.Event{headerAt(0, headerRaw)}, first...)
			es = append(es, outdoorZone(out1, z.id, z.difficulty), raidZone(out1+30000))
			es = append(es, second...)
			es = append(es, outdoorZone(out2, z.id, z.difficulty), raidZone(out2+30000))
			es = append(es, third...)
			r := build(t, es, params())
			if len(r.Runs) != 1 {
				t.Fatalf("runs=%d want 1: an outdoor exit split the inferred run", len(r.Runs))
			}
			run := r.Runs[0]
			if run.InstanceID != 43 || run.Kind != model.RunRaid || len(run.Fights) != 3 {
				t.Fatalf("instance=%d kind=%v fights=%d", run.InstanceID, run.Kind, len(run.Fights))
			}
			for i, want := range [][]model.Event{first, second, third} {
				if run.Fights[i].Partial || !reflect.DeepEqual(run.Fights[i].Events, want) {
					t.Fatalf("fight %d crossed an exit or admitted outside events", i)
				}
			}
		})
	}
}

// The same run when the returns are written only by the next boss pull: each
// pull rejoins the run, and the outdoor trash between stays outside. Before,
// the second exit opened a "raid" run of the open-world map that collected
// the outdoor trash and the later bosses.
func TestInferredInstanceRunEncounterOnlyReturns(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw)}
			var pulls [][]model.Event
			at := int64(1000)
			for i, id := range []int64{7, 8, 9, 10} {
				pull := instanceBoss(id, at, 43, 20)
				pulls = append(pulls, pull)
				es = append(es, pull...)
				if i < 3 {
					out := pull[len(pull)-1].TimeMs + 100
					es = append(es, outdoorZone(out, z.id, z.difficulty), hit(out+5000))
					at = out + 30000
				}
			}
			r := build(t, es, params())
			if len(r.Runs) != 1 {
				t.Fatalf("runs=%d want 1", len(r.Runs))
			}
			run := r.Runs[0]
			if run.InstanceID != 43 || run.Kind != model.RunRaid || len(run.Fights) != 4 {
				t.Fatalf("instance=%d kind=%v fights=%d", run.InstanceID, run.Kind, len(run.Fights))
			}
			for i, want := range pulls {
				if !run.Fights[i].Boss || run.Fights[i].InstanceID != 43 || !reflect.DeepEqual(run.Fights[i].Events, want) {
					t.Fatalf("fight %d is not boss pull %d alone", i, i)
				}
			}
			control := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, es[1:]...)
			if want := only(t, build(t, control, params())); want.NightID != run.NightID || len(want.Fights) != 4 {
				t.Fatal("the inferred run differs from the zone-known reading")
			}
		})
	}
}

// After its first return an inferred run knows its zone and has the
// encounter's difficulty, so a /reload header inside it pauses the run as
// in a zone-known run.
func TestInferredInstanceRunHeaderPauseAfterReturn(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	second := instanceBoss(8, out+31000, 43, 20)
	h := second[len(second)-1].TimeMs + 100
	third := instanceBoss(9, h+2000, 43, 20)
	es := append([]model.Event{headerAt(0, headerRaw)}, first...)
	es = append(es, outdoorZone(out, 1, 0), raidZone(out+30000))
	es = append(es, second...)
	es = append(es, headerAt(h, headerRaw), raidZone(h+1))
	es = append(es, third...)
	r := build(t, es, params())
	if len(r.Runs) != 1 || len(r.Runs[0].Fights) != 3 || r.Runs[0].InstanceID != 43 {
		t.Fatalf("runs=%d want 1 run of 3 fights", len(r.Runs))
	}
}
