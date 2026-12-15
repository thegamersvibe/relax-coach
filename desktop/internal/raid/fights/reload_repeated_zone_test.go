package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Review of #166 (item 1): an idle /reload writes its header and then the
// same instance's zone line twice before the same raid's next line. A
// repeated zone line back into the same instance (with a difficulty) names
// nobody and decides nothing: the rejoin keeps waiting, and the same
// players' pull confirms it (one run, both fights, both deaths). A zone line
// to another instance still ends the wait and splits the run at the header;
// one to the open world keeps it waiting too (pre-review of #166, A2), and
// the same players' pull naming the instance returns to it.
func TestReloadRepeatedSameInstanceZoneLineKeepsWaiting(t *testing.T) {
	logger := loggerPlayer("Dara-Stone-PvP-EU")
	for _, tc := range []struct {
		name   string
		second model.Event
		runs   int
	}{
		{"same-instance", raidZone(300999), 1},
		{"same-instance-repeated", raidZone(300002), 1},
		{"other-instance", modeltest.At(300999).Zone(44, "Invented Keep", 9).Build(), 2},
		{"outside", outdoorZone(300999, 0, 0), 1},
		{"outside-map-id", outdoorZone(300999, 1, 0), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := session(0, 7, logger, false)
			b := session(300000, 8, logger, true)
			b = slices.Insert(b, 2, tc.second)
			if tc.name == "same-instance-repeated" {
				b = slices.Insert(b, 3, raidZone(301000))
			}
			for _, mode := range deathModes {
				r := deathResult(t, append(slices.Clone(a), b...), mode)
				if len(r.Runs) < 1 || (len(r.Runs) == 1) != (tc.runs == 1) || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want %d run(s), no death outside", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, tc.runs)
				}
				if tc.runs == 1 && len(r.Runs[0].Fights) != 2 {
					t.Fatalf("%s: fights=%d want both bosses in the run", mode, len(r.Runs[0].Fights))
				}
				if tc.runs == 2 && r.Runs[0].EndMs != 300000 {
					t.Fatalf("%s: ends=%v want the first run ending at the header 300000", mode, runEnds(r))
				}
			}
		})
	}
}
