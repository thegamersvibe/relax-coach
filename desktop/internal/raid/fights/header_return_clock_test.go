package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// After a return within the gap, a header pause is measured from the return
// zone line, the last line the run read, not from the last pull: a header
// stamped before that line never continues the run, and one less than
// ReentryGapMs after it does, however long ago the last pull was.
func TestHeaderPauseMeasuredFromReturnLine(t *testing.T) {
	const minute = int64(60000)
	gap := params().ReentryGapMs
	for _, tc := range []struct {
		name   string
		back   int64 // the return, after the exit
		header int64 // the header, relative to the return
		runs   int
	}{
		{"header-10min-before-return", 15 * minute, -10 * minute, 2},
		{"header-1ms-before-return", 15 * minute, -1, 2},
		{"header-16min-after-return-36-after-pull", 20 * minute, 16 * minute, 1},
		{"header-just-below-gap-after-return", 20 * minute, gap - 1, 1},
		// Controls.
		{"header-at-gap-after-return", 20 * minute, gap, 2},
		{"header-same-ms-as-return", 15 * minute, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := instanceBoss(7, 1000, 43, 20)
			out := first[len(first)-1].TimeMs + 100
			back := out + tc.back
			h := back + tc.header
			second := instanceBoss(8, max(back, h)+1000, 43, 20)
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
			es = append(es, outdoorZone(out, 1, 0), raidZone(back), headerAt(h, headerRaw), raidZone(h+1))
			es = append(es, second...)
			r := build(t, es, params())
			if len(r.Runs) != tc.runs {
				t.Fatalf("runs=%d want %d", len(r.Runs), tc.runs)
			}
			if tc.runs == 2 && (len(r.Runs[0].Fights) != 1 || len(r.Runs[1].Fights) != 1 || r.Runs[1].Fights[0].StartMs != second[0].TimeMs) {
				t.Fatal("the pull after the header is not its own run")
			}
			if tc.runs == 1 && len(r.Runs[0].Fights) != 2 {
				t.Fatalf("fights=%d want 2", len(r.Runs[0].Fights))
			}
		})
	}
}

// A zone line naming the instance while inside it is also a line the run
// read: a header pause after it is measured from it.
func TestHeaderPauseMeasuredFromSameZoneLine(t *testing.T) {
	const minute = int64(60000)
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	for _, tc := range []struct {
		name   string
		zone   int64 // the repeated zone line, after the last pull
		header int64 // the header, after the repeated zone line
		runs   int
	}{
		{"header-16min-after-zone-36-after-pull", 20 * minute, 16 * minute, 1},
		{"header-before-zone-line", 20 * minute, -1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			z := last + tc.zone
			h := z + tc.header
			second := instanceBoss(8, max(z, h)+1000, 43, 20)
			es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
			es = append(es, raidZone(z), headerAt(h, headerRaw), raidZone(h+1))
			es = append(es, second...)
			r := build(t, es, params())
			if len(r.Runs) != tc.runs {
				t.Fatalf("runs=%d want %d", len(r.Runs), tc.runs)
			}
		})
	}
}
