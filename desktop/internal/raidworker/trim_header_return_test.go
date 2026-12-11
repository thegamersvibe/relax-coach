package raidworker

import "testing"

// Review repro: boss 1, a map-1 exit, a return within the gap, then a
// matching header and its zone line before boss 2. The header pause is
// measured from the return zone line: a header stamped before it splits,
// one 16 min after it (36 min after boss 1) continues the run.
func TestHeaderAfterReturnRunsAndTrims(t *testing.T) {
	const minute = int64(60000)
	for _, tc := range []struct {
		name         string
		back, header int64 // the return after the exit; the header after the return
		want         []int64
	}{
		{"header_10min_before_return", 15 * minute, -10 * minute, []int64{1, 1}},
		{"header_16min_after_return", 20 * minute, 16 * minute, []int64{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			l.hall(1)
			l.pull(1000, 700001)
			exit := int64(70000)
			l.zone(exit, 1, firstExit, 0)
			back := exit + tc.back
			l.hall(back)
			h := back + tc.header
			l.header(h)
			l.hall(h + 1)
			l.pull(max(back, h)+1000, 700002)
			checkRunsAndTrims(t, l.b.Bytes(), tc.want)
		})
	}
}
