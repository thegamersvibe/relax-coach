package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

const day = int64(24 * 3600 * 1000)

// A run on day 2, then lines whose clock goes back (concatenated logs from
// an earlier day, a clock set back): an earlier clock is never "within the
// re-entry gap", so nothing from it continues the run. A header later the
// same session still does, and one a day later does not.
func TestEarlierClockNeverContinuesRun(t *testing.T) {
	first := instanceBoss(7, 2*day, 43, 20)
	last := first[len(first)-1].TimeMs
	for _, tc := range []struct {
		name string
		tail func(second []model.Event) []model.Event
		at   int64 // the second pull's start
		runs int
	}{
		// Rejoin of a header pause (the header itself, then its zone line).
		{"header-earlier-day", func(s []model.Event) []model.Event {
			return append([]model.Event{headerAt(1000, headerRaw), raidZone(1001)}, s...)
		}, 3000, 2},
		{"zone-line-earlier-than-header", func(s []model.Event) []model.Event {
			return append([]model.Event{headerAt(last+100, headerRaw), raidZone(1001)}, s...)
		}, 3000, 2},
		// An encounter-only return after an open-world exit.
		{"encounter-earlier-than-exit", func(s []model.Event) []model.Event {
			return append([]model.Event{outdoorZone(last+100, 1, 0)}, s...)
		}, 3000, 2},
		// Controls.
		{"header-same-session", func(s []model.Event) []model.Event {
			return append([]model.Event{headerAt(last+100, headerRaw), raidZone(last + 101)}, s...)
		}, last + 2000, 1},
		// A client can write lines it buffered before a /reload after the
		// new header, with their earlier clock: they are held as before.
		{"header-then-lines-stamped-before-it", func(s []model.Event) []model.Event {
			h := last + 180000
			early := []model.Event{modeltest.At(last + 1000).Src(alia).Dst(alia).Build(), modeltest.At(h - 3000).Src(bram).Dst(bram).Build()}
			return append(append(append([]model.Event{headerAt(h, headerRaw)}, early...), raidZone(h)), s...)
		}, last + 182000, 1},
		{"header-next-day", func(s []model.Event) []model.Event {
			return append([]model.Event{headerAt(3*day, headerRaw), raidZone(3*day + 1)}, s...)
		}, 3*day + 2000, 2},
		{"encounter-within-gap", func(s []model.Event) []model.Event {
			return append([]model.Event{outdoorZone(last+100, 1, 0)}, s...)
		}, last + 30000, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			second := instanceBoss(8, tc.at, 43, 20)
			es := append([]model.Event{headerAt(2*day-10, headerRaw), raidZone(2*day - 5)}, first...)
			es = append(es, tc.tail(second)...)
			r := build(t, es, params())
			if len(r.Runs) != tc.runs {
				t.Fatalf("runs=%d want %d", len(r.Runs), tc.runs)
			}
			if tc.runs == 2 && (len(r.Runs[0].Fights) != 1 || len(r.Runs[1].Fights) != 1 || r.Runs[1].Fights[0].StartMs != tc.at) {
				t.Fatal("the earlier-clock pull is not its own run")
			}
		})
	}
}
