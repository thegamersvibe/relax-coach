package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 bear FU1 (ruling a): form events are read in log order. A form event
// stamped before the previous one changes the form AT the previous stamp; the
// time between keeps the form he was in. Never sorted by time.
//
// Log order: Applied bear @10%, then Applied cat stamped @9%. Read as logged,
// he is in cat from 10% to the end: bear 0, cat 54000, unknown 6000 (the
// back-filled "none" before the first form event), a cat pull on the feral
// cell. Sorted by time it would flip to a bear pull (bear 54000).
// This test passes on the code before the ruling by design: the walk already
// clamps; the time-sort mutant in test/raid/score/mutants.json is its red.
func TestDruidForm_BackwardStampCountsAtTheLastStamp(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s+n/10, d, formDireBearAura), applied(s+n*9/100, d, formCatAura)}
	})
	if n := f.DurationMs.V; n != 60000 {
		t.Fatalf("fixture pull is %d ms, want 60000", n)
	}
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	wantFormCounts(t, druid, 0, 54000, 6000, "backward stamp")
	wantCell(t, druid, feralMedian, "backward stamp")
}
