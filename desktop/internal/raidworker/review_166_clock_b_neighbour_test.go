package raidworker

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func bDeltaStart(t *testing.T, ds, sp int) []byte {
	t.Helper()
	s := func(n int) time.Duration { return time.Duration(n) * time.Second }
	var head, end, swing, death, exit []byte
	for _, l := range bytes.SplitAfter(tailDeathLog(t, true), []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.Contains(l, []byte(" ENCOUNTER_START,")):
			head = append(head, shiftedLog(t, l, s(ds))...)
		case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
			end = shiftedLog(t, l, s(sp))
		case bytes.Contains(l, []byte("19:01:01.500")):
			swing = l
		case bytes.Contains(l, []byte(" UNIT_DIED,")):
			death = l
		case bytes.Contains(l, []byte("Synthetic Town")):
			exit = shiftedLog(t, l, -338*time.Second)
		default:
			head = append(head, l...)
		}
	}
	return bytes.Join([][]byte{head, shiftedLog(t, swing, s(sp-1)), shiftedLog(t, death, s(sp-1)), shiftedLog(t, swing, s(2*sp)), shiftedLog(t, swing, s(2*sp+1)), end, exit}, nil)
}

func bSpikedStartLog(t *testing.T, ds int) []byte {
	t.Helper()
	var legit, info, v []byte
	for _, l := range bytes.SplitAfter(tailDeathLog(t, true), []byte{'\n'}) {
		if bytes.Contains(l, []byte(" COMBATANT_INFO,")) {
			info = shiftedLog(t, l, -901*time.Millisecond)
		}
		if bytes.Contains(l, []byte("19:01:01.500")) || bytes.Contains(l, []byte(" UNIT_DIED,")) {
			legit = append(legit, shiftedLog(t, l, -2*time.Second)...)
		}
	}
	for _, l := range bytes.SplitAfter(bDeltaStart(t, ds, 20), []byte{'\n'}) {
		if bytes.Contains(l, []byte(" ENCOUNTER_START,")) {
			v = append(v, info...)
		}
		if bytes.Contains(l, []byte("19:01:20.500")) {
			v = append(v, legit...)
		}
		if bytes.Contains(l, []byte("19:00:29.999")) || bytes.Contains(l, []byte("19:00:30.000")) || bytes.Contains(l, []byte("19:00:31.000")) {
			l = shiftedLog(t, l, 20*time.Second)
		}
		v = append(v, l...)
	}
	return v
}

func bSpikedNeighbourLog(t *testing.T) []byte {
	t.Helper()
	var out []byte
	afterStart := false
	for _, l := range bytes.SplitAfter(bSpikedStartLog(t, 20), []byte{'\n'}) {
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

func TestBClockExactReviewerNeighbour(t *testing.T) {
	r := bProbe(t, "exact-reviewer-neighbour", bSpikedNeighbourLog(t), true)
	b, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("BCLOCK %s", b)
	bRetainsOrRefuses(t, r, 1) // #166: never the death twice
}
