package raidworker

import (
	"bytes"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// quietBossLog is syntheticLog's two bosses (the second pulled 120 s after
// the first's END, no line between) with the player dying in the second
// pull at 211,500 ms and, instead of the zone exit, the tail of the
// follow-up review's probe (B1): an earlier-stamped last line, or an
// appended session's header and zone line, both 20 s after the first
// boss's END (81,000 ms).
func quietBossLog(t *testing.T, tail string) []byte {
	t.Helper()
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	write := func(b *bytes.Buffer, ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	var death, end bytes.Buffer
	write(&death, 211500, "UNIT_DIED", append(append(fixture.Actor(model.Actor{}), fixture.Actor(p)...), "0")...)
	switch tail {
	case "eof-earlier-line":
		write(&end, 81000, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
	case "new-session-header":
		write(&end, 81000, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
		write(&end, 81001, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	}
	var out []byte
	for _, l := range bytes.SplitAfter(syntheticLog(t, true, true), []byte{'\n'}) {
		switch {
		case bytes.Contains(l, []byte(" ENCOUNTER_END,700002,")):
			out = append(append(out, death.Bytes()...), l...)
		case bytes.Contains(l, []byte("Synthetic Town")):
		default:
			out = append(out, l...)
		}
	}
	return append(out, end.Bytes()...)
}

// B1 at the publish level, under the #166 item-3 rule: the second boss's
// START follows a quiet stretch longer than PullGapMs and only its own
// lines (at the START's offset) follow it, so its END corroborates nothing
// and the earlier-stamped tail ends the run at 81,000 ms, the death
// outside. The night would lose that death, so it is not published: the
// worker builds no night for it and the pipeline refuses it. (At 23c2020
// it was published with no death.)
func TestQuietStretchBossNightIsRefused(t *testing.T) {
	for _, tail := range []string{"eof-earlier-line", "new-session-header"} {
		t.Run(tail, func(t *testing.T) {
			raw := quietBossLog(t, tail)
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
			if end != 81000 || outside != 1 || len(got) != 0 || len(built) == 0 || built[0].Status != pipeline.StatusRefused {
				t.Fatalf("end=%d outside=%d nights=%+v pipeline=%v want the run ending at 81000 with its night refused", end, outside, got, status)
			}
		})
	}
}
