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

// Review of the #154 follow-up (B1), the reviewer's probe: a boss pulled
// after a quiet stretch longer than PullGapMs has its START off the chain,
// but its own lines follow the START and its END agrees with START plus
// the fight length, so the END still corroborates the clock (as on main).
// An earlier-stamped tail then ends the run at boss 8's END with its death
// inside; at 23c2020 it ended at 71,146 ms with the death outside.
func TestQuietStretchBossEndStillCorroborates(t *testing.T) {
	for _, tail := range []string{"eof-earlier-line", "new-session-header", "control-none"} {
		t.Run(tail, func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, quietBossEvents(tail), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != 161292 || len(r.Runs[0].Fights) != 2 || r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want one run of 2 fights ending at boss 8's END 161292, no death outside", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns)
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
// confirms the off-chain START either.
func TestSpikedStartEndPairCorroboratesNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    bool
		outside int64
	}{
		{"with-fight-lines", true, 1},
		{"start-then-end", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, spikedPairEvents(tc.body), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != 115000 || r.PlayerDeathsOutsideRuns != tc.outside {
					t.Fatalf("%s: runs=%d ends=%v deaths outside=%d want one run ending at the exit 115000, %d outside", mode, len(r.Runs), runEnds(r), r.PlayerDeathsOutsideRuns, tc.outside)
				}
			}
		})
	}
}

// offChainStartEvents is quietBossEvents' earlier-stamped tail with boss
// 8's own lines (two combatant lines and a hit, 1 ms apart) moved so the
// first is stamped delta ms from its START (111,146 ms).
func offChainStartEvents(delta int64) []model.Event {
	b1 := instanceBoss(7, 1000, 43, 20)
	end1 := b1[len(b1)-1].TimeMs
	b2 := instanceBoss(8, end1+60000, 43, 20)
	for i := 1; i < len(b2)-1; i++ {
		b2[i].TimeMs += delta - 1
	}
	es := append([]model.Event{headerAt(0, headerRaw), raidZone(1)}, b1...)
	es = append(es, b2...)
	return append(es, modeltest.At(end1+20000).Info(model.Combatant{PlayerID: bram.ID}).Build())
}

// Both checks on an off-chain START are inclusive at PullGapMs: a line of
// its fight stamped PullGapMs after it, or PullGapMs before it, lets it
// vouch for its END (the run ends there, 161,292 ms); 1 ms further out and
// it does not (the tail ends the run at 71,146 ms).
func TestOffChainStartBoundaries(t *testing.T) {
	for _, tc := range []struct {
		delta, end int64
	}{
		{10000, 161292},
		{10001, 71146},
		{-10000, 161292},
		{-10001, 71146},
	} {
		t.Run(fmt.Sprint("first-line", tc.delta), func(t *testing.T) {
			for _, mode := range deathModes {
				r := deathResult(t, offChainStartEvents(tc.delta), mode)
				if len(r.Runs) != 1 || r.Runs[0].EndMs != tc.end {
					t.Fatalf("%s: runs=%d ends=%v want one run ending at %d", mode, len(r.Runs), runEnds(r), tc.end)
				}
			}
		})
	}
}
