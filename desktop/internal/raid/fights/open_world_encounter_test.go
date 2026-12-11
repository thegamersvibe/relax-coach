package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// fieldWarden is an outdoor boss pull (difficulty 1, 40 players) naming map
// id inst.
func fieldWarden(start, inst int64) []model.Event {
	es := instanceBoss(9, start, inst, 40)
	es[0].Enc.Difficulty, es[len(es)-1].Enc.Difficulty = 1, 1
	return es
}

// An outdoor boss naming a map id the log has already shown as the open
// world (a difficulty-0 zone line) enters no run: between two real runs it
// is in neither, and it opens none of its own.
func TestEncounterOnOpenWorldMapStaysOutside(t *testing.T) {
	const hour = int64(3600000)
	for _, tc := range []struct {
		name string
		exit func(ms int64) []model.Event
		pre  []model.Event // before the first run
	}{
		{"legacy-exit-then-map-1", func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 0, 0), outdoorZone(ms+1, 1, 0)} }, nil},
		{"map-1-exit", func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 1, 0)} }, nil},
		{"map-1-before-the-night", func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 0, 0)} }, []model.Event{outdoorZone(0, 1, 0)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			out := first[len(first)-1].TimeMs + 100
			warden := fieldWarden(out+600000, 1)
			back := out + 4*hour
			second := instanceBoss(8, back+1000, 43, 20)
			es := append(append(append([]model.Event{}, tc.pre...), raidZone(1)), first...)
			es = append(es, tc.exit(out)...)
			es = append(es, warden...)
			es = append(es, raidZone(back))
			es = append(es, second...)
			r := build(t, es, params())
			if len(r.Runs) != 2 {
				t.Fatalf("runs=%d want 2", len(r.Runs))
			}
			for i, run := range r.Runs {
				if run.InstanceID != 43 || len(run.Fights) != 1 {
					t.Fatalf("run %d: instance=%d fights=%d", i, run.InstanceID, len(run.Fights))
				}
				for _, f := range run.Fights {
					if f.EncounterID == 9 {
						t.Fatalf("run %d holds the outdoor boss", i)
					}
				}
			}
			if r.Runs[0].EndMs != out {
				t.Fatalf("first run end=%d want %d", r.Runs[0].EndMs, out)
			}
		})
	}
}

// Documented, unchanged: a map id the log shows as the open world only after
// the pull (no earlier difficulty-0 zone line names it) is read as an
// instance when the pull names it, as before.
func TestEncounterOnMapSeenOpenOnlyLaterUnchanged(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	warden := fieldWarden(out+600000, 1)
	end := warden[len(warden)-1].TimeMs
	es := append([]model.Event{raidZone(1)}, first...)
	es = append(es, outdoorZone(out, 0, 0))
	es = append(es, warden...)
	es = append(es, outdoorZone(end+10, 1, 0))
	r := build(t, es, params())
	if len(r.Runs) != 2 || r.Runs[1].InstanceID != 1 || len(r.Runs[1].Fights) != 1 || r.Runs[1].Fights[0].EncounterID != 9 {
		t.Fatalf("runs=%d", len(r.Runs))
	}
}

// A real instance, never shown as the open world, is still entered by its
// encounter alone, also after other maps were shown as the open world.
func TestEncounterEntryAfterOtherOpenWorldMaps(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	second := instanceBoss(8, out+30000, 44, 20)
	es := append([]model.Event{outdoorZone(0, 9, 0), raidZone(1)}, first...)
	es = append(es, outdoorZone(out, 1, 0), outdoorZone(out+1, 0, 0))
	es = append(es, second...)
	r := build(t, es, params())
	if len(r.Runs) != 2 || r.Runs[1].InstanceID != 44 || len(r.Runs[1].Fights) != 1 {
		t.Fatalf("runs=%d", len(r.Runs))
	}
}
