package fights

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"testing"
)

// Review of #166 (pre-review B). Reuses the checked-in fights fixtures. One unspiked death and the same
// ENCOUNTER_START/END are retained; only early neighbouring timestamps differ.
func TestBClockFightRegression(t *testing.T) {
	for _, gap := range []int64{9000, 10000, 11000, 60000} {
		for _, variant := range []string{"control", "negative-info", "sparse"} {
			for _, tail := range []string{"none", "eof-earlier", "header-earlier", "exit-earlier"} {
				for _, mode := range deathModes {
					t.Run(fmt.Sprintf("%s/gap%d/%s/%s", variant, gap, tail, mode), func(t *testing.T) {
						b1 := instanceBoss(7, 1000, 43, 20)
						end1 := b1[len(b1)-1].TimeMs
						b2 := instanceBoss(8, end1+gap, 43, 20)
						es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, b1...)
						if variant == "negative-info" {
							b2[1].TimeMs -= 3600000
						}
						if variant == "sparse" {
							es = append(es, b2[0], hit(b2[0].TimeMs+29000))
						} else {
							es = append(es, b2[:len(b2)-1]...)
						}
						es = append(es, scopeDeath(b2[0].TimeMs+30000), b2[len(b2)-1])
						earlier := end1 + gap/2
						switch tail {
						case "eof-earlier":
							es = append(es, modeltest.At(earlier).Info(model.Combatant{PlayerID: bram.ID}).Build())
						case "header-earlier":
							es = append(es, headerAt(earlier, headerRaw), outdoorZone(earlier+1, 0, 0))
						case "exit-earlier":
							es = append(es, outdoorZone(earlier, 0, 0))
						}
						got := deathResult(t, es, mode)
						t.Logf("end=%v outside=%d", runEnds(got), got.PlayerDeathsOutsideRuns)
						// #166: a run that drops the death must be AmbiguousClock
						// (refused), never published without it.
						if len(got.Runs) != 1 || got.PlayerDeathsOutsideRuns != 0 && !got.Runs[0].AmbiguousClock {
							t.Fatalf("genuine boss death excluded: runs=%d outside=%d", len(got.Runs), got.PlayerDeathsOutsideRuns)
						}
					})
				}
			}
		}
	}
}
