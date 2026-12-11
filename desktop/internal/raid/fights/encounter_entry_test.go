package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Some logs write no zone line when the group goes back into an instance
// after an open-world exit: the next line naming the instance is the boss
// pull's ENCOUNTER_START. That pull enters the instance it names; the lines
// before it stay outside, and no fight spans the exit.
func encounterEntryLog(z struct {
	name       string
	id         int64
	difficulty int64
}, back, inst int64) (first, second []model.Event, out int64, es []model.Event) {
	first = instanceBoss(7, 1000, 43, 20)
	out = first[len(first)-1].TimeMs + 100
	es = append([]model.Event{raidZone(1)}, first...)
	es = append(es, outdoorZone(out, z.id, z.difficulty), hit(out+1), hit(out+2), outdoorZone(out+3, 1, 0))
	second = instanceBoss(8, out+back, inst, 20)
	es = append(es, second...)
	return first, second, out, es
}

// params with instance 44 listed in instances.json (a raid): a pull alone
// opens a new run only for a listed instance.
func listed44() Params {
	p := params()
	classify := p.InstanceKind
	p.InstanceKind = func(id, size int64) (model.RunKind, bool) {
		if id == 44 {
			return model.RunRaid, true
		}
		return classify(id, size)
	}
	return p
}

// Another listed instance named by an encounter after the exit: the first
// run ends at the exit, and the encounter opens that instance's run with its
// pull.
func TestEncounterEntersOtherInstanceAfterOutdoorExit(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			first, second, out, es := encounterEntryLog(z, 30000, 44)
			r := build(t, es, listed44())
			if len(r.Runs) != 2 {
				t.Fatalf("runs=%d want 2: the outdoor pull was dropped or joined", len(r.Runs))
			}
			a, b := r.Runs[0], r.Runs[1]
			if a.InstanceID != 43 || a.EndMs != out || len(a.Fights) != 1 || !reflect.DeepEqual(a.Fights[0].Events, first) {
				t.Fatalf("first run: instance=%d end=%d want %d fights=%d", a.InstanceID, a.EndMs, out, len(a.Fights))
			}
			if b.InstanceID != 44 || b.StartMs != second[0].TimeMs || len(b.Fights) != 1 || b.Fights[0].Partial || !reflect.DeepEqual(b.Fights[0].Events, second) {
				t.Fatalf("second run: instance=%d start=%d fights=%d", b.InstanceID, b.StartMs, len(b.Fights))
			}
			if b.Fights[0].DifficultyID != 2 || b.InstanceName != "" {
				t.Fatalf("second run: difficulty=%d name=%q", b.Fights[0].DifficultyID, b.InstanceName)
			}
		})
	}
}

// The same pull naming an unlisted instance opens no run: the first run
// ends at the exit and holds only its own pull.
func TestEncounterOnUnlistedInstanceStaysOutside(t *testing.T) {
	for _, z := range outdoorZones {
		t.Run(z.name, func(t *testing.T) {
			first, _, out, es := encounterEntryLog(z, 30000, 44)
			r := only(t, build(t, es, params()))
			if r.InstanceID != 43 || r.EndMs != out || len(r.Fights) != 1 || !reflect.DeepEqual(r.Fights[0].Events, first) {
				t.Fatalf("instance=%d end=%d want %d fights=%d", r.InstanceID, r.EndMs, out, len(r.Fights))
			}
		})
	}
}

// The instance just left, named by an encounter within the re-entry gap,
// continues the run (as a zone return would); at the gap or later it is a
// new run of that instance.
func TestEncounterReentersSameInstance(t *testing.T) {
	gap := params().ReentryGapMs
	for _, z := range outdoorZones {
		for _, tc := range []struct {
			name string
			back int64 // after the exit
			runs int
		}{
			{"within-gap", 30000, 1},
			{"just-below-gap", gap - 1, 1},
			{"at-gap", gap, 2},
			{"past-gap", 2 * gap, 2},
		} {
			t.Run(z.name+"/"+tc.name, func(t *testing.T) {
				first, second, out, es := encounterEntryLog(z, tc.back, 43)
				r := build(t, es, params())
				if len(r.Runs) != tc.runs {
					t.Fatalf("runs=%d want=%d", len(r.Runs), tc.runs)
				}
				if tc.runs == 1 {
					run := r.Runs[0]
					if run.InstanceID != 43 || len(run.Fights) != 2 || run.EndMs != second[len(second)-1].TimeMs {
						t.Fatalf("instance=%d fights=%d end=%d", run.InstanceID, len(run.Fights), run.EndMs)
					}
					for i, want := range [][]model.Event{first, second} {
						if run.Fights[i].Partial || !reflect.DeepEqual(run.Fights[i].Events, want) {
							t.Fatalf("fight %d crossed the exit or admitted outside lines", i)
						}
					}
					continuous := only(t, build(t, append(append([]model.Event{raidZone(1)}, first...), second...), params()))
					if run.NightID != continuous.NightID {
						t.Fatal("the encounter return changed the night identity")
					}
					return
				}
				a, b := r.Runs[0], r.Runs[1]
				if a.EndMs != out || len(a.Fights) != 1 || b.InstanceID != 43 || b.StartMs != second[0].TimeMs || len(b.Fights) != 1 || !reflect.DeepEqual(b.Fights[0].Events, second) {
					t.Fatalf("end=%d want %d; second instance=%d start=%d fights=%d", a.EndMs, out, b.InstanceID, b.StartMs, len(b.Fights))
				}
			})
		}
	}
}

// Encounters that name no instance, instance 0, or an open-world map
// (difficulty 0) stay outside, as before, even when the instance the pull
// would name is listed.
func TestOutdoorEncounterStaysOutside(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(e *model.Encounter)
	}{
		{"no-instance", func(e *model.Encounter) { e.InstanceID = model.Opt{} }},
		{"instance-0", func(e *model.Encounter) { e.InstanceID = model.Some(0) }},
		{"open-world-map", func(e *model.Encounter) { e.InstanceID, e.Difficulty = model.Some(1), 0 }},
		// A map no zone line has shown: difficulty 0 alone keeps it outside.
		{"unseen-map-difficulty-0", func(e *model.Encounter) { e.InstanceID, e.Difficulty = model.Some(44), 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, second, out, es := encounterEntryLog(outdoorZones[1], 30000, 44)
			start := len(es) - len(second)
			enc := *es[start].Enc
			tc.edit(&enc)
			es[start].Enc = &enc
			r := only(t, build(t, es, listed44()))
			if r.EndMs != out || len(r.Fights) != 1 {
				t.Fatalf("end=%d want %d fights=%d", r.EndMs, out, len(r.Fights))
			}
		})
	}
}

// A run opened by an encounter reads its later zone lines as for any run:
// its own zone-in continues it, an outdoor exit pauses it, and a return
// within the gap rejoins it.
func TestEncounterEnteredRunFollowsZones(t *testing.T) {
	_, second, _, es := encounterEntryLog(outdoorZones[1], 30000, 44)
	end := second[len(second)-1].TimeMs
	inst44 := func(ms int64) model.Event { e := raidZone(ms); e.Zone.InstanceID = 44; return e }
	es = append(es, inst44(end+10))
	third := instanceBoss(9, end+20, 44, 20)
	es = append(es, third...)
	out2 := third[len(third)-1].TimeMs + 100
	es = append(es, outdoorZone(out2, 1, 0), hit(out2+1), inst44(out2+30000))
	fourth := instanceBoss(10, out2+30001, 44, 20)
	es = append(es, fourth...)
	r := build(t, es, listed44())
	if len(r.Runs) != 2 {
		t.Fatalf("runs=%d want 2", len(r.Runs))
	}
	b := r.Runs[1]
	if b.InstanceID != 44 || len(b.Fights) != 3 || b.EndMs != fourth[len(fourth)-1].TimeMs {
		t.Fatalf("instance=%d fights=%d end=%d", b.InstanceID, len(b.Fights), b.EndMs)
	}
	for i, want := range [][]model.Event{second, third, fourth} {
		if b.Fights[i].Partial || !reflect.DeepEqual(b.Fights[i].Events, want) {
			t.Fatalf("fight %d crossed an exit", i)
		}
	}
}

// Entering another instance by its encounter ends the pending run: a zone
// return to the first instance afterwards, even within its gap, is a new run.
func TestEncounterEntryEndsPendingRun(t *testing.T) {
	_, second, out, es := encounterEntryLog(outdoorZones[1], 30000, 44)
	end := second[len(second)-1].TimeMs
	es = append(es, outdoorZone(end+10, 1, 0), raidZone(out+60000))
	third := instanceBoss(9, out+60001, 43, 20)
	es = append(es, third...)
	r := build(t, es, listed44())
	if len(r.Runs) != 3 || r.Runs[0].EndMs != out || r.Runs[1].InstanceID != 44 || r.Runs[1].EndMs != end+10 || r.Runs[2].InstanceID != 43 || len(r.Runs[2].Fights) != 1 {
		t.Fatalf("runs=%d", len(r.Runs))
	}
}

// An instance visited with no lines, then the open world, then a pull naming
// another instance: the run takes no zone name and the encounter's
// difficulty, so its trash keeps it and an open-world map still exits it.
func TestEncounterEntryAfterEmptyVisit(t *testing.T) {
	second := instanceBoss(8, 5000, 44, 20)
	end := second[len(second)-1].TimeMs
	es := []model.Event{raidZone(1), outdoorZone(100, 1, 0), hit(101)}
	es = append(es, second...)
	es = append(es, hit(end+5000), outdoorZone(end+6000, 1, 0), hit(end+6001))
	r := only(t, build(t, es, listed44()))
	if r.InstanceID != 44 || r.InstanceName != "" || len(r.Fights) != 2 || r.EndMs != end+6000 {
		t.Fatalf("instance=%d name=%q fights=%d end=%d", r.InstanceID, r.InstanceName, len(r.Fights), r.EndMs)
	}
	if trash := r.Fights[1]; trash.Boss || trash.DifficultyID != 2 || trash.InstanceID != 44 || len(trash.Events) != 1 {
		t.Fatalf("trash: difficulty=%d instance=%d events=%d", trash.DifficultyID, trash.InstanceID, len(trash.Events))
	}
}
