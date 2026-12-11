package raidworker

// Review of #166 at 69e98c7, item 3: the reviewer's probe. spikedStartLog
// with its START 20 s late and only the combatant line after the START
// shifted +20 s with it (1,001 -> 21,001 ms). That line shares the START's
// clock error, so it does not vouch for the START: the END corroborates
// nothing and the run ends at the exit (62,000 ms), the spiked copy of the
// death outside. The START is off the chain with an END agreeing with it
// after the run's end, which a quiet stretch before a real pull also gives,
// so the night is not published at all: never with the death twice (at
// 69e98c7: end 81,000, 2 deaths in the source, pack and draft).

import (
	"bytes"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

func spikedNeighbourLog(t *testing.T) []byte {
	t.Helper()
	var out []byte
	afterStart := false
	for _, l := range bytes.SplitAfter(spikedStartLog(t, 20), []byte{'\n'}) {
		switch {
		case bytes.Contains(l, []byte(" ENCOUNTER_START,")):
			afterStart = true
		case afterStart && bytes.Contains(l, []byte(" COMBATANT_INFO,")):
			l, afterStart = shiftedLog(t, l, 20*time.Second), false
		}
		out = append(out, l...)
	}
	return out
}

func TestSpikedNeighbourDoesNotVouchForStart(t *testing.T) {
	raw := spikedNeighbourLog(t)
	if !bytes.Contains(raw, []byte("19:00:21.001")) {
		t.Fatal("fixture: the combatant line after the START is not at 21,001 ms")
	}
	end, outside := qClock(t, raw)
	got := publishNights(t, raw)
	built, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	var status []pipeline.Status
	for _, n := range built {
		status = append(status, n.Status)
	}
	if end != 62000 || outside != 1 || len(got) != 0 || len(built) != 1 || built[0].Status != pipeline.StatusRefused || len(built[0].File.Bytes) != 0 {
		t.Fatalf("end=%d outside=%d nights=%+v pipeline=%v want the run ending at the exit 62000 and no night published", end, outside, got, status)
	}
}
