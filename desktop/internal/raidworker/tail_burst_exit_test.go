package raidworker

import (
	"bytes"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Review repro (r4, a): tailDeathLog with only its last SWING_DAMAGE_LANDED
// (61,500 ms) and UNIT_DIED (61,550 ms) shifted by +1 h, the boss's END at
// 61,000 and the legacy exit at 400,000 unchanged, in the same line order.
// The exit comes back more than PullGapMs before the two spiked lines, so the
// run ends at the exit and the death lies after it: the night is refused.
// Without the death line it is published, and the trimmed copy reads the same.
func TestTerminalSpikedBurstThenExitKeepsDeathOut(t *testing.T) {
	raw := tailDeathLog(t, true)
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	swing := append(fixture.Actor(boss), fixture.Actor(p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	died := append(append(fixture.Actor(model.Actor{}), fixture.Actor(p)...), "0")
	shift := func(ms int64, name string, f []fixture.Field) {
		t.Helper()
		var from, to bytes.Buffer
		if fixture.Write(&from, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...) != nil ||
			fixture.Write(&to, at.Add(time.Duration(ms+3600000)*time.Millisecond), 0, name, f...) != nil {
			t.Fatal("fixture write")
		}
		if bytes.Count(raw, from.Bytes()) != 1 {
			t.Fatalf("fixture: %s at %d ms not found once", name, ms)
		}
		raw = bytes.Replace(raw, from.Bytes(), to.Bytes(), 1)
	}
	shift(61500, "SWING_DAMAGE_LANDED", swing)
	shift(61550, "UNIT_DIED", died)
	refusedForDeaths(t, raw, rules(t), 0)
	raw = withoutLastDeath(t, raw)
	if got := packDeaths(t, raw); got != 0 {
		t.Fatalf("canonical deaths=%d want 0", got)
	}
	checkRunsAndTrims(t, raw, []int64{1})
}
