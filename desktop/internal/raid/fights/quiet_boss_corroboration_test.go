package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// quietBossEvents is boss 7 (1,000 to 51,146 ms), no line for 60 s, then
// boss 8 (111,146 to 161,292 ms) with a player's death at 111,148 ms, and
// then the tail: an earlier-stamped last line, an appended session's
// header and zone line, both at boss 7's END + 20 s, or nothing.
func quietBossEvents(tail string) []model.Event {
	b1 := instanceBoss(7, 1000, 43, 20)
	end1 := b1[len(b1)-1].TimeMs
	b2 := instanceBoss(8, end1+60000, 43, 20)
	es := []model.Event{headerAt(0, headerRaw), raidZone(1)}
	es = append(es, b1...)
	es = append(es, b2[:len(b2)/2]...)
	es = append(es, scopeDeath(b2[len(b2)/2].TimeMs))
	es = append(es, b2[len(b2)/2:]...)
	switch tail {
	case "eof-earlier-line":
		es = append(es, modeltest.At(end1+20000).Info(model.Combatant{PlayerID: bram.ID}).Build())
	case "new-session-header":
		es = append(es, headerAt(end1+20000, headerRaw), outdoorZone(end1+20001, 0, 0))
	}
	return es
}

// Review of the #154 follow-up (B1), the reviewer's probe, under the
// #166 item-3 rule: boss 8's START follows a quiet stretch longer than
// PullGapMs, and only its own lines (at the START's offset from the chain)
// follow it, so nothing trusted vouches for it and its END corroborates
// nothing. An earlier-stamped tail ends the run at 71,146 ms with boss 8's
// death outside it: that run is marked AmbiguousClock (its night is not
// published) rather than published without the death. With no tail the run
// ends at boss 8's END and is published as before.
func TestQuietStretchBossClockIsAmbiguous(t *testing.T) {
	for _, tc := range []struct {
		tail      string
		end       int64
		ambiguous bool
	}{
		{"eof-earlier-line", 71146, true},
		{"new-session-header", 71146, true},
		{"control-none", 161292, false},
	} {
		t.Run(tc.tail, func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, quietBossEvents(tc.tail), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != tc.end || r.Runs[0].AmbiguousClock != tc.ambiguous {
					t.Fatalf("%s: runs=%d ends=%v ambiguous=%v want one run ending at %d, ambiguous=%v", mode, len(r.Runs), runEnds(r), len(r.Runs) == 1 && r.Runs[0].AmbiguousClock, tc.end, tc.ambiguous)
				}
			}
		})
	}
}

// spikedPairEvents is a run whose second boss has its START and END both
// stamped an hour late (they agree: START + fightMs is the END's stamp)
// while its own lines keep the run's clock: boss 7 at 1,000 to 51,146 ms;
// boss 8's START at 3,661,000 ms, its combatant lines and hit at 61,001 to
// 61,003 ms, the boss's swing and a player's death at 70,000 / 70,050 ms,
// a copy of them spiked to the hour (3,670,000 / 3,670,050 ms), the END at
// 3,711,146 ms; then trash at 112,000 ms and a zone exit at 115,000 ms.
// body=false drops the lines between the START and the END (the spiked
// copy too): nothing of the fight confirms or contradicts the START.
func spikedPairEvents(body bool) []model.Event {
	const h = 3600000
	b1 := instanceBoss(7, 1000, 43, 20)
	b2 := instanceBoss(8, 61000, 43, 20)
	b2[0].TimeMs += h
	b2[len(b2)-1].TimeMs += h
	swing := func(ms int64) model.Event { return modeltest.At(ms).Src(giant).Dst(alia).Damage(10, -1).Build() }
	es := []model.Event{headerAt(0, headerRaw), raidZone(1)}
	es = append(es, b1...)
	es = append(es, b2[0])
	if body {
		es = append(es, b2[1:len(b2)-1]...)
		es = append(es, swing(70000), scopeDeath(70050), swing(h+70000), scopeDeath(h+70050))
	}
	es = append(es, b2[len(b2)-1])
	return append(es, hit(112000), outdoorZone(115000, 0, 0))
}

// A START and END spiked together corroborate nothing: the agreement bound
// alone would trust the END an hour on, stretching the run to it with the
// spiked copy of the death inside (the death counted twice). The fight's
// own lines come back more than PullGapMs before the START, so the START
// vouches for no END; the clock-came-back reset then ends the run at the
// exit, the spiked copy outside. With no line between them, nothing
// confirms or contradicts the off-chain START: the run is marked
// AmbiguousClock (#166 item 3).
func TestSpikedStartEndPairCorroboratesNothing(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      bool
		outside   int64
		ambiguous bool
	}{
		{"with-fight-lines", true, 1, false},
		{"start-then-end", false, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, spikedPairEvents(tc.body), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != 115000 || r.PlayerDeathsOutsideRuns != tc.outside || r.Runs[0].AmbiguousClock != tc.ambiguous {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want one run ending at the exit 115000, %d outside, ambiguous=%v", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, tc.outside, tc.ambiguous)
				}
			}
		})
	}
}

// offChainStartEvents is boss 7 (chain to its END, 51,146 ms), boss 8
// pulled 15 s later (66,146 ms, off the chain), its own lines (two
// combatant lines and a hit, 1 ms apart) moved so the first is stamped at
// first, and an earlier-stamped last line at 71,146 ms.
func offChainStartEvents(first int64, tail bool) []model.Event {
	b1 := instanceBoss(7, 1000, 43, 20)
	end1 := b1[len(b1)-1].TimeMs
	b2 := instanceBoss(8, end1+15000, 43, 20)
	for i := 1; i < len(b2)-1; i++ {
		b2[i].TimeMs = first + int64(i) - 1
	}
	es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, b1...)
	es = append(es, b2...)
	if !tail { // its END's fight length ends it exactly at its stamp
		end := &es[len(es)-1]
		end.Enc.FightMs = model.Some(end.TimeMs - b2[0].TimeMs)
		return es
	}
	return append(es, modeltest.At(end1+20000).Info(model.Combatant{PlayerID: bram.ID}).Build())
}

// The END of an off-chain boss often carries a fight length a little past its
// own stamp. When it is the run's last line, the run ends at it and drops no
// line of the fight: not ambiguous (#162 follow-up: a night whose copy opens
// with a flask line was refused). A death stamped past the END, though read
// before it, is dropped, so that run stays ambiguous.
func TestFightLengthPastTheLastLineIsNotAmbiguous(t *testing.T) {
	for _, tc := range []struct {
		name        string
		over, death int64 // past the END's stamp; death 0: none
		ambiguous   bool
	}{
		{"exact", 0, 0, false},
		{"1 ms", 1, 0, false},
		{"pull gap", 10000, 0, false},
		{"death at the END", 9000, -1, false},
		{"death past the END", 9000, 8000, true},
		{"death past the fight length", 7000, 8000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := offChainStartEvents(66147, false)
			end := es[len(es)-1]
			start := end.TimeMs - end.Enc.FightMs.V
			enc := *end.Enc
			enc.FightMs = model.Some(end.TimeMs - start + tc.over)
			end.Enc = &enc
			es = es[:len(es)-1]
			if tc.death != 0 {
				es = append(es, scopeDeath(end.TimeMs+tc.death))
			}
			es = append(es, end)
			for _, mode := range deathModes {
				r := deathResult(t, es, mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != end.TimeMs || r.Runs[0].AmbiguousClock != tc.ambiguous {
					t.Fatalf("%s: runs=%d ends=%v ambiguous=%v want one run ending at %d, ambiguous=%v", mode, len(r.Runs), runEnds(r), len(r.Runs) == 1 && r.Runs[0].AmbiguousClock, end.TimeMs, tc.ambiguous)
				}
			}
		})
	}
}

// #166 item 3: an off-chain START is vouched for only by a later line of
// its fight stamped within PullGapMs of it and within PullGapMs of the
// trusted clock before it (boss 7's END, 51,146 ms). Inclusive: a first
// line at 61,146 ms vouches (the run ends at boss 8's END, 116,292 ms);
// at 61,147 ms it shares only the START's offset, vouches for nothing, and
// the earlier-stamped tail ends the run at 71,146 ms, marked AmbiguousClock.
// A first line more than PullGapMs before the START (56,145 ms) but on the
// chain shows the START spiked: the run ends at the tail and is not
// ambiguous. Lines more than PullGapMs before the chain too (all three below
// 41,146 ms, first at 41,143) may be the spiked ones themselves: they show
// nothing, and the run is ambiguous (pre-review of #166, B1); the third at
// 41,146 (first at 41,144) is on the chain again. With no
// tail the run ends at boss 8's END and nothing is lost: not ambiguous.
// (The START at 66,146 ms is more than PullGapMs past every line
// before it, so it is off the chain.)
func TestOffChainStartBoundaries(t *testing.T) {
	for _, tc := range []struct {
		first, end int64
		ambiguous  bool
		tail       bool
	}{
		{61146, 116292, false, true},
		{61147, 71146, true, true},
		{66147, 71146, true, true},
		{56146, 116292, false, true},
		{56145, 71146, false, true},
		{66147, 116292, false, false},
		{41144, 71146, false, true},
		{41143, 71146, true, true},
	} {
		t.Run(fmt.Sprint("first-line-at-", tc.first, "-tail-", tc.tail), func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, offChainStartEvents(tc.first, tc.tail), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != tc.end || r.Runs[0].AmbiguousClock != tc.ambiguous {
					t.Fatalf("%s: runs=%d ends=%v ambiguous=%v want one run ending at %d, ambiguous=%v", mode, len(r.Runs), runEnds(r), len(r.Runs) == 1 && r.Runs[0].AmbiguousClock, tc.end, tc.ambiguous)
				}
			}
		})
	}
}
