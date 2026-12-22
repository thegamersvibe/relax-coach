package raidworker

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// How the first synthetic raid run ends after its last trash pull. The
// published range must end at the run's last consumed line: the line before
// the event that ended the run, whatever that event is.
type runEnding int

const (
	// The group leaves the instance 47 ms after the pull's last combat, comes
	// back within ReentryGapMs (the exit is cancelled), and then the log ends.
	cancelledExitThenEOF runEnding = iota
	// ... and then a later session's file header starts a second run.
	cancelledExitThenHeader
	// ... and then another instance's zone-in starts a second run.
	cancelledExitThenOtherInstance
	// No exit: idle in-instance lines run on past PullGapMs after the pull's
	// last combat, and then the log ends.
	idleThenEOF
	// No exit: the same idle lines, then a repeated zone-in to the same
	// instance (a loading screen inside it), and then the log ends.
	idleThenSameZone
	// No exit: the same idle lines, then another instance's zone-in.
	idleThenOtherInstance
	// No exit: another instance's zone-in 47 ms after the pull's last combat.
	// Only that zone-in line (the next run's own line) says the pull ended
	// with the run, so no trim that ends at this run's last line keeps it.
	otherInstanceRightAfterPull
	// No exit: town lines (training-dummy combat) after a zone exit belong to
	// no run; a second raid run follows after ReentryGapMs.
	exitThenTownThenSecondRun
)

const (
	otherInstance = "Synthetic Crypt" // a second raid instance, never left by an exit
	townZone      = "Synthetic Town"
	dummyName     = "Training Dummy"
)

// Independently invented wire rows, never a captured or anonymized player log.
// lastLine is the first run's last consumed line (with its line end), pullEnd
// the end of its last fight line (the trash pull's last hit).
func lastLineLog(t *testing.T, ending runEnding) (raw, lastLine []byte, pullEnd int) {
	t.Helper()
	c := rules(t).Scoring.Fights
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) []byte {
		t.Helper()
		start := b.Len()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
		return append([]byte{}, b.Bytes()[start:]...)
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	trash := model.Actor{ID: "Creature-0-0-0-0-700100-00000002", Name: "Practice Sentry", Flags: 0xa48}
	dummy := model.Actor{ID: "Creature-0-0-0-0-700200-00000003", Name: dummyName, Flags: 0xa48}
	hit := func(ms int64, src, dst model.Actor) []byte {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
		f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		f = append(f, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
		return line(ms, "SPELL_DAMAGE", f...)
	}
	swing := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
		line(ms, "SWING_DAMAGE_LANDED", f...)
	}
	// A buff on the player: consumed by the run, never a fight of its own.
	idle := func(ms int64) []byte {
		f := append(fixture.Actor(p), fixture.Actor(p)...)
		f = append(f, "900002", fixture.Text("Practice Ward"), "0x1", "BUFF")
		return line(ms, "SPELL_AURA_APPLIED", f...)
	}
	encounter := func(start int64, id int64, instance fixture.Field) {
		line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", instance)
		line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		hit(start+29000, p, boss)
		swing(start+30000, boss, p)
		line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	}
	header := func(ms int64) {
		line(ms, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	}
	header(0)
	line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	encounter(1000, 700001, "555")
	// The trash pull: 9.9 s of combat, the run's last fight.
	hit(120000, p, trash)
	swing(125000, trash, p)
	lastLine = hit(129900, p, trash)
	pullEnd = b.Len()
	lastCombat := int64(129900)
	if 47 > c.PullGapMs || 2*c.PullGapMs >= c.ReentryGapMs/2 {
		t.Fatal("fixture: windows no longer fit the invented timings")
	}
	crypt := func(ms int64) {
		line(ms, "ZONE_CHANGE", "556", fixture.Text(otherInstance), "1")
		encounter(ms+1000, 700003, "556")
	}
	switch ending {
	case cancelledExitThenEOF, cancelledExitThenHeader, cancelledExitThenOtherInstance:
		exit := lastCombat + 47
		line(exit, "ZONE_CHANGE", "0", fixture.Text(townZone), "0")
		back := exit + c.ReentryGapMs/2
		lastLine = line(back, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
		switch ending {
		case cancelledExitThenHeader:
			header(back + 3600000)
			line(back+3600001, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
			encounter(back+3601000, 700002, "555")
		case cancelledExitThenOtherInstance:
			crypt(back + 1000)
		}
	case idleThenEOF, idleThenSameZone, idleThenOtherInstance:
		idle(lastCombat + c.PullGapMs/2)
		lastLine = idle(lastCombat + 2*c.PullGapMs)
		switch ending {
		case idleThenSameZone:
			lastLine = line(lastCombat+2*c.PullGapMs+500, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
		case idleThenOtherInstance:
			crypt(lastCombat + 2*c.PullGapMs + 1000)
		}
	case otherInstanceRightAfterPull:
		crypt(lastCombat + 47)
	case exitThenTownThenSecondRun:
		exit := lastCombat + 47
		lastLine = line(exit, "ZONE_CHANGE", "0", fixture.Text(townZone), "0")
		hit(exit+5000, p, dummy)
		hit(exit+6000, p, dummy)
		back := exit + c.ReentryGapMs + 60000
		line(back, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
		encounter(back+1000, 700002, "555")
		line(back+200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Harbor"), "0")
	}
	return b.Bytes(), lastLine, pullEnd
}

// The end of the run's last consumed line, from end (the end of a line inside
// the run) on. An independent model of the rule for the synthetic fixtures,
// not nightRange: lines inside the instance extend the run; the first zone exit
// to instance 0 is the run's line and the outside lines after it are not; a
// re-entry to the run's instance within ReentryGapMs cancels the exit and is
// the run's line; a header, another instance's zone-in or a later re-entry
// ends the run without being its line.
func throughRunEnd(t *testing.T, raw []byte, end int) int {
	t.Helper()
	gap := rules(t).Scoring.Fights.ReentryGapMs
	var report logfmt.ParseReport
	var instance, exitMs int64
	exited, last := false, int64(end)
	for e := range logfmt.Decode(bytes.NewReader(raw), &report) {
		zone := e.Kind == model.ZoneChange && e.Zone != nil
		if e.Offset < int64(end) {
			if e.Kind == model.Header {
				instance = 0
			}
			if zone && e.Zone.InstanceID != 0 {
				instance = e.Zone.InstanceID
			}
			continue
		}
		switch {
		case e.Kind == model.Header:
			return int(last)
		case zone && e.Zone.InstanceID == 0:
			if !exited {
				exited, exitMs, last = true, e.TimeMs, e.Offset+e.Len
			}
		case zone && e.Zone.InstanceID == instance && !exited:
			last = e.Offset + e.Len
		case zone && e.Zone.InstanceID == instance && e.TimeMs-exitMs < gap:
			exited, last = false, e.Offset+e.Len
		case zone:
			return int(last)
		case !exited:
			last = e.Offset + e.Len
		}
	}
	if report.ReadError != nil {
		t.Fatal(report.ReadError)
	}
	return int(last)
}

// The trimmed night equals the whole source's (night equal apart from
// contentHash/sourceLog, same score) and ends with the run's last consumed line.
func assertTrimEndsAtLastLine(t *testing.T, raw, lastLine []byte, source Analysis) {
	t.Helper()
	trimmed, actual := trimAndAnalyze(t, raw, source)
	if err := trimmedNightEquivalent(source, []Analysis{actual}); err != nil {
		t.Fatal(err)
	}
	assertWholeNightEqual(t, source, actual)
	if actual.CoverageSum != source.CoverageSum || actual.CoverageCount != source.CoverageCount || actual.Bosses != source.Bosses {
		t.Fatal("trimmed night scores differently")
	}
	if !bytes.HasSuffix(trimmed, lastLine) {
		t.Fatal("trimmed night does not end with the run's last consumed line")
	}
	if source.offset != 0 || !bytes.Equal(trimmed, raw[:source.length]) {
		t.Fatal("trimmed bytes are not the first run's analysis range")
	}
}

// Shape (a): an exit cancelled by a re-entry within ReentryGapMs, then the log
// ends (or a header or another instance starts the next run) with no further
// fight. The source closed the last pull at that exit; the trimmed night keeps
// the exit and the re-entry (the run's last line), so it reads the same.
func TestTrimCancelledExitKeepsRunToItsLastLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending runEnding
		runs   int
	}{
		{"eof", cancelledExitThenEOF, 1},
		{"header", cancelledExitThenHeader, 2},
		{"other_instance", cancelledExitThenOtherInstance, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, lastLine, pullEnd := lastLineLog(t, tc.ending)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != tc.runs {
				t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
			}
			types, partial := nightPullFlags(t, runs[0].Night.Bytes)
			if len(types) != 2 || types[1] != "pull" || partial[1] {
				t.Fatalf("fixture: source's last pull must be a complete trash pull: %v %v", types, partial)
			}
			if !bytes.Contains(lastLine, []byte(`ZONE_CHANGE,555,"Synthetic Hall"`)) {
				t.Fatal("fixture: the run's last line must be the re-entry")
			}
			if end := throughRunEnd(t, raw, pullEnd); end != bytes.Index(raw, lastLine)+len(lastLine) {
				t.Fatalf("fixture: model ends the run at %d", end)
			}
			assertTrimEndsAtLastLine(t, raw, lastLine, runs[0])
			if tc.runs == 2 {
				if runs[1].offset != int64(bytes.Index(raw, lastLine)+len(lastLine)) {
					t.Fatal("the next run's gap does not start right after this run's last line")
				}
				trimmed, actual := trimAndAnalyze(t, raw, runs[1])
				if err := trimmedNightEquivalent(runs[1], []Analysis{actual}); err != nil {
					t.Fatalf("run 1: %v", err)
				}
				if bytes.Contains(trimmed, lastLine) {
					t.Fatal("run 1 holds run 0's last line")
				}
			}
		})
	}
}

// Shape (b): the log ends inside the raid, with idle in-instance lines more
// than PullGapMs after the last pull's combat and no exit. Those lines closed
// the pull in the source; the trimmed night keeps them. A repeated zone-in to
// the same instance is a line of the run too, and is kept when it is the last.
func TestTrimIdleLinesAfterLastPullKeepRunToItsLastLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending runEnding
	}{
		{"idle", idleThenEOF},
		{"same_zone", idleThenSameZone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, lastLine, pullEnd := lastLineLog(t, tc.ending)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 1 {
				t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
			}
			types, partial := nightPullFlags(t, runs[0].Night.Bytes)
			if len(types) != 2 || types[1] != "pull" || partial[1] {
				t.Fatalf("fixture: source's last pull must be a complete trash pull: %v %v", types, partial)
			}
			if !bytes.HasSuffix(raw, lastLine) || throughRunEnd(t, raw, pullEnd) != len(raw) {
				t.Fatal("fixture: the log must end with the run's last line")
			}
			assertTrimEndsAtLastLine(t, raw, lastLine, runs[0])
		})
	}
}

// Shape (c): another instance's zone-in ends the run, no exit. The idle lines
// past PullGapMs closed the pull in the source; the trimmed night keeps them,
// and the next run's gap (with its zone-in) starts right after them.
func TestTrimOtherInstanceZoneInKeepsRunToItsLastLine(t *testing.T) {
	raw, lastLine, pullEnd := lastLineLog(t, idleThenOtherInstance)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	types, partial := nightPullFlags(t, runs[0].Night.Bytes)
	if len(types) != 2 || types[1] != "pull" || partial[1] {
		t.Fatalf("fixture: source's last pull must be a complete trash pull: %v %v", types, partial)
	}
	end := bytes.Index(raw, lastLine) + len(lastLine)
	if throughRunEnd(t, raw, pullEnd) != end || !bytes.HasPrefix(raw[end:], zoneExitLine(t, raw, otherInstance)) {
		t.Fatal("fixture: the other instance's zone-in must follow the run's idle line")
	}
	assertTrimEndsAtLastLine(t, raw, lastLine, runs[0])
	if runs[1].offset != int64(end) {
		t.Fatal("the next run's gap does not start right after this run's last line")
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[1])
	if err := trimmedNightEquivalent(runs[1], []Analysis{actual}); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if !bytes.Contains(trimmed, zoneExitLine(t, raw, otherInstance)) || bytes.Contains(trimmed, lastLine) {
		t.Fatal("run 1 lost its zone-in or holds run 0's last line")
	}
}

// The limit of the rule, and a positive control for the trim guard: when
// another instance's zone-in comes within PullGapMs of the last pull's combat,
// only that line (the next run's zone-in) closed the pull in the source. It is
// not this run's line, so the trimmed night reads as a log cut mid-pull and is
// refused, never published with a different partial flag.
func TestTrimOtherInstanceRightAfterPullIsRefused(t *testing.T) {
	raw, lastLine, pullEnd := lastLineLog(t, otherInstanceRightAfterPull)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	types, partial := nightPullFlags(t, runs[0].Night.Bytes)
	if len(types) != 2 || types[1] != "pull" || partial[1] {
		t.Fatalf("fixture: source's last pull must be a complete trash pull: %v %v", types, partial)
	}
	if throughRunEnd(t, raw, pullEnd) != pullEnd {
		t.Fatal("fixture: the pull's last hit must be the run's last line")
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if !bytes.HasSuffix(trimmed, lastLine) || bytes.Contains(trimmed, []byte(otherInstance)) {
		t.Fatal("the range must end at the pull's last line, before the next run's zone-in")
	}
	err = trimmedNightEquivalent(runs[0], []Analysis{actual})
	if err == nil || err.Error() != "trimmed night differs from source: fights[1].partial" {
		t.Fatalf("lossy trim not refused on the partial flag: %v", err)
	}
	trimmed, actual = trimAndAnalyze(t, raw, runs[1])
	if err := trimmedNightEquivalent(runs[1], []Analysis{actual}); err != nil || !bytes.Contains(trimmed, []byte(otherInstance)) {
		t.Fatalf("run 1 lost its zone-in: %v", err)
	}
}

// Town lines after a zone exit belong to no run in the source. Under S2 (R9)
// the next night's copy starts at its zone-in, so it leaves them out, as the
// source reads them: they never enter either night, and both nights equal the
// whole source's.
func TestTrimTownLinesAfterExitStayOutOfNights(t *testing.T) {
	raw, lastLine, pullEnd := lastLineLog(t, exitThenTownThenSecondRun)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	for i, run := range runs {
		if strings.Contains(string(run.Night.Bytes), dummyName) {
			t.Fatalf("source night %d holds the town fight", i)
		}
	}
	if throughRunEnd(t, raw, pullEnd) != bytes.Index(raw, lastLine)+len(lastLine) {
		t.Fatal("fixture: the zone exit must be the run's last line")
	}
	assertTrimEndsAtLastLine(t, raw, lastLine, runs[0])
	trimmed, _ := trimAndAnalyze(t, raw, runs[0])
	if bytes.Contains(trimmed, []byte(dummyName)) {
		t.Fatal("run 0's range holds town lines after its exit")
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[1])
	if !bytes.Contains(raw[runs[1].offset:raid2ZoneIn(t, raw)], []byte(dummyName)) {
		t.Fatal("fixture: the town lines must lie in the later night's gap")
	}
	if bytes.Contains(trimmed, []byte(dummyName)) {
		t.Fatal("the S2 copy of the later night holds the town lines")
	}
	if err := trimmedNightEquivalent(runs[1], []Analysis{actual}); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	assertWholeNightEqual(t, runs[1], actual)
	if strings.Contains(string(actual.Night.Bytes), dummyName) {
		t.Fatal("town lines entered the later trimmed night")
	}
}
