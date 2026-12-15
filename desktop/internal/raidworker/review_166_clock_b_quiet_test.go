package raidworker

import (
	"bytes"
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"os"
	"testing"
	"time"
)

// Byte-for-byte construction from 69e98c7 quietBossLog, renamed only.
// Bosses at 1..61s and 181..241s; death 211.5s; early tail 81s.
func bOriginalQuiet(t *testing.T, tail string) []byte {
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
func TestBClockOriginalLostDeath(t *testing.T) {
	for _, tail := range []string{"eof-earlier-line", "new-session-header", "control-none"} {
		t.Run(tail, func(t *testing.T) {
			r := bProbe(t, "original-23c2020/"+tail, bOriginalQuiet(t, tail), os.Getenv("B_WORKER") == "1")
			b, e := json.Marshal(r)
			if e != nil {
				t.Fatal(e)
			}
			t.Logf("BCLOCK %s", b)
			if os.Getenv("B_REQUIRE_PUBLISH") == "1" && (len(r.Nights) != 1 || r.Nights[0].Draft != 1) {
				t.Fatalf("original lost-death case no longer publishes exactly one death")
			}
			// #166: published with its one death, or refused; never short.
			bRetainsOrRefuses(t, bProbe(t, "original-23c2020/"+tail, bOriginalQuiet(t, tail), true), 1)
		})
	}
}
