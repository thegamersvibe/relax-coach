package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// An outdoor boss pull naming a map id that instances.json does not list
// opens no run of its own, whether or not a zone line has shown that map.
// Review repro: a legacy ZONE_CHANGE,0 exit, then Field Warden (difficulty 1,
// 40 players) naming map 1, with no map-1 zone line anywhere before it.
func TestEncounterOnUnlistedMapOpensNoRun(t *testing.T) {
	const hour = int64(3600000)
	for _, tc := range []struct {
		name string
		exit func(ms int64) []model.Event
		inst int64 // the map id the outdoor pull names
	}{
		{"legacy-exit-map-1", func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 0, 0)} }, 1},
		{"map-9-exit-map-1", func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 9, 0)} }, 1},
		{"legacy-exit-unlisted-instance", func(ms int64) []model.Event { return []model.Event{outdoorZone(ms, 0, 0)} }, 44},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			out := first[len(first)-1].TimeMs + 100
			warden := fieldWarden(out+600000, tc.inst)
			back := out + 4*hour
			second := instanceBoss(8, back+1000, 43, 20)
			es := append([]model.Event{raidZone(1)}, first...)
			es = append(es, tc.exit(out)...)
			es = append(es, warden...)
			es = append(es, raidZone(back))
			es = append(es, second...)
			r := build(t, es, params())
			if len(r.Runs) != 2 {
				t.Fatalf("runs=%d want 2: the outdoor pull opened a run", len(r.Runs))
			}
			for i, run := range r.Runs {
				if run.InstanceID != 43 || len(run.Fights) != 1 || run.Fights[0].EncounterID == 9 {
					t.Fatalf("run %d: instance=%d fights=%d", i, run.InstanceID, len(run.Fights))
				}
			}
			if r.Runs[0].EndMs != out {
				t.Fatalf("first run end=%d want %d", r.Runs[0].EndMs, out)
			}
		})
	}
}

// A pull naming instance 0 opens no run even if the classifier lists every
// id: instance 0 is the open world.
func TestEncounterNamingZeroOpensNoRun(t *testing.T) {
	p := params()
	p.InstanceKind = func(int64, int64) (model.RunKind, bool) { return model.RunRaid, true }
	first := instanceBoss(7, 1000, 43, 20)
	out := first[len(first)-1].TimeMs + 100
	es := append([]model.Event{raidZone(1)}, first...)
	es = append(es, outdoorZone(out, 0, 0))
	es = append(es, instanceBoss(8, out+4*3600000, 0, 20)...)
	r := only(t, build(t, es, p))
	if r.InstanceID != 43 || len(r.Fights) != 1 || r.EndMs != out {
		t.Fatalf("instance=%d fights=%d end=%d want 43 / 1 / %d", r.InstanceID, len(r.Fights), r.EndMs, out)
	}
}
