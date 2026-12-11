package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A burst of clock-spiked lines after a boss's END (the boss's swing and a
// player death stamped an hour late), then the line that ends the run. The
// END is the run's last corroborated boss END: an ending line stamped before
// it reads as stamped at it, so the burst never counts and the death stays
// outside the run. Review repro (r6): an exit stamped 1 ms before the END
// skipped the burst check and ended the run at the burst's death, an hour
// late; at or after the END it was dropped. Corroborated trash after the END
// still ends the run (the burst is dropped, the trash kept).
func TestEndingBeforeCorroboratedEndDropsSpikedBurst(t *testing.T) {
	const hour = int64(3600000)
	boss := instanceBoss(7, 1000, 43, 20)
	end := boss[len(boss)-1].TimeMs
	for _, tc := range []struct {
		name  string
		at    int64 // the ending line's clock
		trash bool  // corroborated trash 4 s and 8 s after the END
		want  int64
	}{
		{"1ms-before-end", end - 1, false, end},
		{"pull-gap-plus-one-before-end", end - 10001, false, end},
		{"a-day-before-end", end - 24*hour, false, end},
		{"trash-then-1ms-before-end", end - 1, true, end + 8000},
		{"at-end", end, false, end},
		{"1ms-after-end", end + 1, false, end + 1},
		{"minutes-after-end", end + 339000, false, end + 339000},
	} {
		for _, kind := range []string{"legacy-exit", "open-world-exit", "header", "other-instance"} {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				tail := map[string]model.Event{
					"legacy-exit":     outdoorZone(tc.at, 0, 0),
					"open-world-exit": outdoorZone(tc.at, 1, 0),
					"header":          headerAt(tc.at, headerRaw),
					"other-instance":  outdoorZone(tc.at, 42, 2),
				}[kind]
				es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, boss...)
				if tc.trash {
					es = append(es, modeltest.At(end+4000).Src(alia).Dst(giant).Damage(100, -1).Build(), modeltest.At(end+8000).Src(alia).Dst(giant).Damage(100, -1).Build())
				}
				es = append(es, modeltest.At(end+hour+500).Src(giant).Dst(alia).Damage(100, -1).Build(), scopeDeath(end+hour+550), tail)
				for _, mode := range deathModes {
					r := deathResult(t, es, mode)
					if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 {
						t.Fatalf("%s: runs=%d want the raid run first", mode, len(r.Runs))
					}
					if run := r.Runs[0]; run.EndMs != tc.want || r.PlayerDeathsOutsideRuns != 1 {
						t.Fatalf("%s: end=%d deaths outside=%d want %d, 1 (END %d, ending line %d)", mode, run.EndMs, r.PlayerDeathsOutsideRuns, tc.want, end, tc.at)
					}
				}
			})
		}
	}
}
