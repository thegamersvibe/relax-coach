package raidworker

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
)

// packDeaths counts the deaths in the format-2 pack of raw's one published
// night, over every fight slice.
func packDeaths(t *testing.T, raw []byte) int {
	t.Helper()
	p := formatTwoOnly(t, raw)
	deaths := 0
	for _, part := range p.Parts {
		if !strings.Contains(part.Path, "fight-") {
			continue
		}
		var slice struct {
			Deaths []json.RawMessage `json:"deaths"`
		}
		if err := json.Unmarshal(gunzipAll(t, part.Gzip), &slice); err != nil {
			t.Fatal(err)
		}
		deaths += len(slice.Deaths)
	}
	return deaths
}

// Review repro (a): tailDeathLog without its final exit, then a same-instance
// zone line stamped at 61,549 ms, 1 ms before the recorded death. The run
// does not end before the death's line, so the night keeps the death and its
// boss, as without the zone line.
func TestTrailingEarlierZoneLineKeepsTailDeath(t *testing.T) {
	raw := tailDeathLog(t, true)
	exit := zoneExitLine(t, raw, "Synthetic Town")
	if !bytes.HasSuffix(raw, exit) {
		t.Fatal("fixture: tailDeathLog must end with its exit")
	}
	noExit := raw[:len(raw)-len(exit)]
	var zone bytes.Buffer
	if err := fixture.Write(&zone, time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC).Add(61549*time.Millisecond), 0, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1"); err != nil {
		t.Fatal(err)
	}
	withZone := append(append([]byte{}, noExit...), zone.Bytes()...)
	want := packDeaths(t, noExit)
	if want != 1 {
		t.Fatalf("fixture: deaths without the zone line=%d want 1", want)
	}
	if got := packDeaths(t, withZone); got != want {
		t.Fatalf("deaths with a trailing earlier zone line=%d want %d", got, want)
	}
	checkRunsAndTrims(t, withZone, []int64{1})
}

// tailDeathLog with its final exit stamped at 61,549 ms, 1 ms before the
// recorded death the run read: the run does not end before the death's line,
// so the night keeps the death, as with the exit after it.
func TestEarlierStampedZoneExitKeepsTailDeath(t *testing.T) {
	raw := tailDeathLog(t, true)
	exit := zoneExitLine(t, raw, "Synthetic Town")
	if !bytes.HasSuffix(raw, exit) {
		t.Fatal("fixture: tailDeathLog must end with its exit")
	}
	noExit := raw[:len(raw)-len(exit)]
	var early bytes.Buffer
	if err := fixture.Write(&early, time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC).Add(61549*time.Millisecond), 0, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0"); err != nil {
		t.Fatal(err)
	}
	withEarly := append(append([]byte{}, noExit...), early.Bytes()...)
	want := packDeaths(t, raw)
	if want != 1 {
		t.Fatalf("fixture: deaths with the exit after the death=%d want 1", want)
	}
	if got := packDeaths(t, withEarly); got != want {
		t.Fatalf("deaths with the exit stamped before the death=%d want %d", got, want)
	}
	checkRunsAndTrims(t, withEarly, []int64{1})
}

// Review repro R3-2: tailDeathLog without its final exit, then a
// same-instance zone line stamped before the recorded death and a /reload
// header after that line but still before the death. The header pauses the
// run and the log ends: the run ends at the header but not before the death,
// so the night keeps the death, as without the two lines.
func TestTrailingEarlierZoneLineAndHeaderKeepTailDeath(t *testing.T) {
	raw := tailDeathLog(t, true)
	exit := zoneExitLine(t, raw, "Synthetic Town")
	if !bytes.HasSuffix(raw, exit) {
		t.Fatal("fixture: tailDeathLog must end with its exit")
	}
	noExit := raw[:len(raw)-len(exit)]
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	var zone, stamp bytes.Buffer
	if err := fixture.Write(&zone, at.Add(61400*time.Millisecond), 0, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1"); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Write(&stamp, at.Add(61450*time.Millisecond), 0, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1"); err != nil {
		t.Fatal(err)
	}
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	reload := append(stamp.Bytes()[:bytes.Index(stamp.Bytes(), []byte("  ZONE_CHANGE,"))], header[bytes.Index(header, []byte("  COMBAT_LOG_VERSION,")):]...)
	tail := append(append(append([]byte{}, noExit...), zone.Bytes()...), reload...)
	want := packDeaths(t, noExit)
	if want != 1 {
		t.Fatalf("fixture: deaths without the two lines=%d want 1", want)
	}
	if got := packDeaths(t, tail); got != want {
		t.Fatalf("deaths with a trailing earlier zone line and header=%d want %d", got, want)
	}
	checkRunsAndTrims(t, tail, []int64{1})
}
