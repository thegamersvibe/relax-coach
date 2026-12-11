package fights

import (
	"slices"
	"testing"
)

// Pre-review of #166 (A2): an idle header keeps a pending /reload join
// waiting only when it has the run's log format. A header with another
// format is another session: the run ends at the first header, and the
// same players' later pull is a new run (as a changed format never
// continues a run). The control with the same format joins.
func TestReloadChangedFormatHeaderSplits(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	other := slices.Clone(headerRaw)
	other[4] = "other-build"
	for _, tc := range []struct {
		name string
		raw  []string
		runs int
	}{{"changed-format", other, 2}, {"same-format", headerRaw, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			a := session(0, 7, logger, false)
			b := session(300000, 8, logger, true)
			b = slices.Insert(b, 2, headerAt(300500, tc.raw), raidZone(300501))
			for _, mode := range deathModes {
				r := deathResult(t, append(slices.Clone(a), b...), mode)
				if len(r.Runs) != tc.runs || r.PlayerDeathsOutsideRuns != 0 || tc.runs == 2 && r.Runs[0].EndMs != 300000 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want %d", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, tc.runs)
				}
			}
		})
	}
}
