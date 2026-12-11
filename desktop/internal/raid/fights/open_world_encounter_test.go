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

// An outdoor boss naming an unlisted map id the log has already shown as
// the open world (a difficulty-0 zone line) enters no run: between two real
// runs it is in neither, and it opens none of its own.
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

// A map id the log shows as the open world only after the pull is not
// listed in instances.json, so its pull opens no run either.
func TestEncounterOnMapSeenOpenOnlyLaterStaysOutside(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	warden := fieldWarden(out+600000, 1)
	end := warden[len(warden)-1].TimeMs
	es := append([]model.Event{raidZone(1)}, first...)
	es = append(es, outdoorZone(out, 0, 0))
	es = append(es, warden...)
	es = append(es, outdoorZone(end+10, 1, 0))
	r := only(t, build(t, es, params()))
	if r.InstanceID != 43 || len(r.Fights) != 1 || r.Fights[0].EncounterID != 7 || r.EndMs != out {
		t.Fatalf("instance=%d fights=%d end=%d", r.InstanceID, len(r.Fights), r.EndMs)
	}
}

// A listed instance is still entered by its encounter alone, also after
// other maps were shown as the open world.
func TestEncounterEntryAfterOtherOpenWorldMaps(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	second := instanceBoss(8, out+30000, 44, 20)
	es := append([]model.Event{outdoorZone(0, 9, 0), raidZone(1)}, first...)
	es = append(es, outdoorZone(out, 1, 0), outdoorZone(out+1, 0, 0))
	es = append(es, second...)
	r := build(t, es, listed44())
	if len(r.Runs) != 2 || r.Runs[1].InstanceID != 44 || len(r.Runs[1].Fights) != 1 {
		t.Fatalf("runs=%d", len(r.Runs))
	}
}

// A log that starts outdoors with no zone line: a world boss naming map 1
// (difficulty 1) infers a run for "instance" 1. The client's map-1
// difficulty-0 zone line then exits it and shows map 1 as the open world, so
// a second world boss naming map 1 within ReentryGapMs is no return: it and
// the outdoor trash after it stay outside, and the run ends at the exit. A
// real instance left by the same map line still rejoins by its next pull.
func TestOutdoorInferredRunNotRejoinedByWorldBoss(t *testing.T) {
	warden := func(id, start int64) []model.Event {
		es := fieldWarden(start, 1)
		es[0].Enc.ID, es[len(es)-1].Enc.ID = id, id
		return es
	}
	for _, tc := range []struct {
		name     string
		first    []model.Event
		second   func(start int64) []model.Event
		bosses   []int64
		unlisted int64
	}{
		{"world-boss-on-the-exit-map", warden(9, 1000), func(at int64) []model.Event { return warden(10, at) }, []int64{9}, 1},
		{"instance-left-by-map-1", instanceBoss(7, 1000, 43, 20), func(at int64) []model.Event { return instanceBoss(8, at, 43, 20) }, []int64{7, 8}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end1 := tc.first[len(tc.first)-1].TimeMs
			exit := end1 + 100
			second := tc.second(end1 + 600000)
			end2 := second[len(second)-1].TimeMs
			es := append([]model.Event{}, tc.first...)
			es = append(es, outdoorZone(exit, 1, 0))
			es = append(es, second...)
			es = append(es, hit(end2+60000), hit(end2+60001))
			res := build(t, es, params())
			r := only(t, res)
			var bosses []int64
			for _, f := range r.Fights {
				if f.Boss {
					bosses = append(bosses, f.EncounterID)
				}
			}
			want := len(tc.bosses)
			if len(bosses) != want || bosses[0] != tc.bosses[0] || bosses[want-1] != tc.bosses[want-1] {
				t.Fatalf("bosses=%v want %v", bosses, tc.bosses)
			}
			if tc.unlisted != 0 && (len(r.Fights) != 1 || r.EndMs != exit) {
				t.Fatalf("fights=%d end=%d want 1 / %d: the outdoor run took the second pull or its trash", len(r.Fights), r.EndMs, exit)
			}
			if res.UnlistedInstancePulls != tc.unlisted {
				t.Fatalf("unlisted pulls=%d want %d", res.UnlistedInstancePulls, tc.unlisted)
			}
		})
	}
}
