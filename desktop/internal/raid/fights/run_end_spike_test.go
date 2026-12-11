package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// One line outside every fight with a clock spike (stamped two hours late)
// does not move the run's end: a run that ends without a zone exit ends at
// its last line, or at a later fight line or death it read, never at a
// stray spike. Review repro R3-3: a boss, a combatant line stamped +2 h,
// then trash and the log ends; the end stays the trash's last line and the
// cut trash stays partial. The same for a spiked same-instance zone line,
// and for a run ended by a header's pause or another instance.
func TestClockSpikeOutsideFightsKeepsRunEnd(t *testing.T) {
	const hour = int64(3600000)
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	for _, spike := range []struct {
		name string
		e    model.Event
	}{
		{"combatant-info", modeltest.At(last + 2*hour).Info(model.Combatant{PlayerID: bram.ID}).Build()},
		{"same-instance-zone-line", raidZone(last + 2*hour)},
	} {
		for _, tail := range []struct {
			name    string
			es      []model.Event
			end     int64
			partial bool
		}{
			{"eof", nil, last + 6000, true},
			{"header-pause", []model.Event{headerAt(last+7000, headerRaw)}, last + 7000, true},
			{"other-instance", []model.Event{modeltest.At(last+7000).Zone(42, "Invented Den", 2).Build()}, last + 7000, false},
		} {
			t.Run(spike.name+"/"+tail.name, func(t *testing.T) {
				es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, first...)
				es = append(es, spike.e)
				es = append(es, modeltest.At(last+5000).Src(alia).Dst(giant).Damage(100, -1).Build(), modeltest.At(last+6000).Src(alia).Dst(giant).Damage(100, -1).Build())
				es = append(es, tail.es...)
				r := build(t, es, params())
				if len(r.Runs) == 0 || r.Runs[0].InstanceID != 43 || len(r.Runs[0].Fights) != 2 {
					t.Fatalf("runs=%d want the raid run first with the boss and the trash", len(r.Runs))
				}
				run := r.Runs[0]
				if run.EndMs != tail.end {
					t.Fatalf("end=%d want %d (the spike is at %d)", run.EndMs, tail.end, last+2*hour)
				}
				if trash := run.Fights[1]; trash.Boss || trash.Partial != tail.partial {
					t.Fatalf("trash boss=%v partial=%v want partial=%v", trash.Boss, trash.Partial, tail.partial)
				}
			})
		}
	}
}

// The run's end never precedes its fight lines or player deaths, even when
// those are the only lines that carry the latest clock: a boss's END line,
// or a player death after the boss's tail (outside every fight), then a
// same-instance zone line stamped before it, and the log ends.
func TestRunEndNeverBeforeItsFightOrDeath(t *testing.T) {
	first := instanceBoss(7, 1000, 43, 20)
	last := first[len(first)-1].TimeMs
	death := last + 3000 // past TailMs: in the run, in no fight
	for _, tc := range []struct {
		name    string
		after   []model.Event
		end     int64
		noFight int64
	}{
		{"boss-end-line", []model.Event{raidZone(last - 1)}, last, 0},
		{"death-outside-fights", []model.Event{scopeDeath(death), raidZone(death - 1)}, death, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append([]model.Event{raidZone(1)}, first...)
			es = append(es, tc.after...)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != tc.end {
					t.Fatalf("%s: runs=%d end=%d want 1 run ending %d", mode, len(r.Runs), r.Runs[0].EndMs, tc.end)
				}
				if r.PlayerDeathsOutsideRuns != 0 || r.PlayerDeathsInRunsWithoutFight != tc.noFight {
					t.Fatalf("%s: deaths outside=%d in no fight=%d want 0, %d", mode, r.PlayerDeathsOutsideRuns, r.PlayerDeathsInRunsWithoutFight, tc.noFight)
				}
			}
		})
	}
}
