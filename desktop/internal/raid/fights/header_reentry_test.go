package fights

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

var headerRaw = []string{"22", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", "invented-build", "PROJECT_ID", "18"}

func headerAt(ms int64, raw []string) model.Event {
	return model.Event{Kind: model.Header, TimeMs: ms, Raw: raw}
}

// A /reload or relog inside the instance writes a new header and then the
// same zone again: the run goes on; the fight in progress ends at the header.
func TestHeaderInsideInstanceRejoins(t *testing.T) {
	for _, tc := range []struct {
		name   string
		quiet  bool  // non-combat lines between the header and the zone line
		zoneAt int64 // after the header
	}{
		{"same-ms", false, 0},
		{"state-lines-then-zone", true, 0},
		{"zone-a-minute-later", true, 60000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			h := first[len(first)-1].TimeMs + 100
			second := instanceBoss(8, h+tc.zoneAt+1000, 43, 20)
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
			es = append(es, headerAt(h, headerRaw))
			if tc.quiet {
				es = append(es, modeltest.At(h).Src(alia).Dst(alia).Build(), modeltest.At(h+tc.zoneAt).Src(bram).Dst(bram).Build())
			}
			es = append(es, raidZone(h+tc.zoneAt))
			es = append(es, second...)
			r := only(t, build(t, es, params()))
			if r.InstanceID != 43 || len(r.Fights) != 2 || r.StartMs != first[0].TimeMs || r.EndMs != second[len(second)-1].TimeMs || r.LogVersion != 22 || !r.Advanced {
				t.Fatalf("instance=%d fights=%d start=%d end=%d", r.InstanceID, len(r.Fights), r.StartMs, r.EndMs)
			}
			for i, want := range [][]model.Event{first, second} {
				if r.Fights[i].Partial || !reflect.DeepEqual(r.Fights[i].Events, want) {
					t.Fatalf("fight %d crossed the header or admitted lines before the zone line", i)
				}
			}
		})
	}
}

// A trash pull cut by the header is closed there and marked partial, as a
// header always did; the run itself continues.
func TestHeaderInsideInstanceClosesTrashPull(t *testing.T) {
	es := []model.Event{headerAt(0, headerRaw), raidZone(1), hit(1000), hit(2000), headerAt(2500, headerRaw), raidZone(2500), hit(3000)}
	r := only(t, build(t, es, params()))
	if len(r.Fights) != 2 || !r.Fights[0].Partial || len(r.Fights[0].Events) != 2 || r.Fights[1].StartMs != 3000 {
		t.Fatalf("fights=%d", len(r.Fights))
	}
}

// What a header still ends: another instance, the open world, a return after
// the gap, a header a gap after the run's last line (a later session), a
// changed log format, a second header or combat before any zone
// line. The run ends at the header as before.
func TestHeaderInsideInstanceStillSplits(t *testing.T) {
	gap := params().ReentryGapMs
	other := []string{"22", "ADVANCED_LOG_ENABLED", "0", "BUILD_VERSION", "invented-build", "PROJECT_ID", "18"}
	newer := []string{"23", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", "invented-build", "PROJECT_ID", "18"}
	build2 := []string{"22", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", "invented-build-2", "PROJECT_ID", "18"}
	for _, tc := range []struct {
		name  string
		after func(h int64) []model.Event
		late  int64 // the header's time after h
	}{
		{"other-instance", func(h int64) []model.Event {
			return []model.Event{headerAt(h, headerRaw), modeltest.At(h).Zone(44, "Invented Vault", 9).Build()}
		}, 0},
		{"outdoor-map", func(h int64) []model.Event {
			return []model.Event{headerAt(h, headerRaw), outdoorZone(h, 1, 0), raidZone(h + 30000)}
		}, 0},
		{"legacy-outside", func(h int64) []model.Event {
			return []model.Event{headerAt(h, headerRaw), outdoorZone(h, 0, 0), raidZone(h + 30000)}
		}, 0},
		{"after-gap", func(h int64) []model.Event { return []model.Event{headerAt(h, headerRaw), raidZone(h + gap)} }, 0},
		{"later-session", func(h int64) []model.Event {
			return []model.Event{headerAt(h+gap-100, headerRaw), raidZone(h + gap - 99)}
		}, gap - 100},
		{"advanced-off", func(h int64) []model.Event { return []model.Event{headerAt(h, other), raidZone(h)} }, 0},
		{"newer-version", func(h int64) []model.Event { return []model.Event{headerAt(h, newer), raidZone(h)} }, 0},
		{"other-build", func(h int64) []model.Event { return []model.Event{headerAt(h, build2), raidZone(h)} }, 0},
		{"second-header", func(h int64) []model.Event {
			return []model.Event{headerAt(h, headerRaw), headerAt(h+5, headerRaw), raidZone(h + 5)}
		}, 0},
		{"combat-before-zone", func(h int64) []model.Event {
			return []model.Event{headerAt(h, headerRaw), hit(h + 5), raidZone(h + 20000)}
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			h := first[len(first)-1].TimeMs + 100
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
			es = append(es, tc.after(h)...)
			last := es[len(es)-1].TimeMs
			es = append(es, instanceBoss(8, last+1000, 43, 20)...)
			r := build(t, es, params())
			if len(r.Runs) < 2 || r.Runs[0].EndMs != h+tc.late || len(r.Runs[0].Fights) != 1 || r.Runs[0].Fights[0].Partial {
				t.Fatalf("runs=%d first end=%d want %d", len(r.Runs), r.Runs[0].EndMs, h+tc.late)
			}
		})
	}
}

// Lines between a header and combat that comes before any zone line are read
// exactly as before the change: they start the next run.
func TestHeaderThenCombatKeepsLinesBeforeIt(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	h := first[len(first)-1].TimeMs + 100
	es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
	es = append(es, headerAt(h, headerRaw), modeltest.At(h+5).Src(alia).Dst(alia).Build(), hit(h+10))
	r := build(t, es, params())
	if len(r.Runs) != 2 || r.Runs[1].StartMs != h+5 || r.Runs[0].EndMs != h {
		t.Fatalf("runs=%d", len(r.Runs))
	}
}

// Headers in a legacy-style log that never left the instance and whose zone
// is unknown keep splitting: nothing to rejoin.
func TestHeaderWithoutKnownInstanceSplits(t *testing.T) {
	for _, zone := range []bool{false, true} {
		t.Run(fmt.Sprintf("outdoor-zone-%v", zone), func(t *testing.T) {
			es := []model.Event{headerAt(0, headerRaw)}
			if zone {
				es = append(es, outdoorZone(1, 1, 0))
			}
			es = append(es, hit(1000), headerAt(2000, headerRaw))
			if zone {
				es = append(es, outdoorZone(2000, 1, 0))
			}
			es = append(es, hit(30000))
			r := build(t, es, params())
			if len(r.Runs) != 2 {
				t.Fatalf("runs=%d", len(r.Runs))
			}
		})
	}
}
