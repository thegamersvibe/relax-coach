package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// How the synthetic raid run below ends.
type zoneExitEnding int

const (
	// The group leaves the instance 47 ms after the last trash pull's last
	// combat line; a second run (zone-in, boss) starts after ReentryGapMs.
	exitThenSecondRun zoneExitEnding = iota
	// Same lines, but the zone-in comes back within ReentryGapMs: the exit is
	// cancelled and the second boss joins the first run.
	exitCancelledByReentry
	// The log ends 47 ms after the trash pull's last combat line (no exit).
	endOfFileAfterPull
	// exitThenSecondRun with a complete outdoor boss encounter (instance 0,
	// no zone line) between the exit and the second run's zone-in 4 h later.
	// The whole source ignores it: the exit put the parser outside.
	exitThenOutdoorBossThenSecondRun
)

const outdoorBoss = "Field Warden" // the outdoor encounter's name; never in a night

const (
	firstExit  = "Synthetic Town"   // zone left by the first run
	secondExit = "Synthetic Harbor" // zone left by the second run
)

// Independently invented wire rows, never a captured or anonymized player log.
func zoneExitLog(t *testing.T, ending zoneExitEnding) []byte {
	t.Helper()
	c := rules(t).Scoring.Fights
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	trash := model.Actor{ID: "Creature-0-0-0-0-700100-00000002", Name: "Practice Sentry", Flags: 0xa48}
	hit := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
		f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		f = append(f, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
		line(ms, "SPELL_DAMAGE", f...)
	}
	swing := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
		line(ms, "SWING_DAMAGE_LANDED", f...)
	}
	encounter := func(start int64, id int64) {
		line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "555")
		line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		hit(start+29000, p, boss)
		swing(start+30000, boss, p)
		line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	encounter(1000, 700001)
	// The trash pull: 9.9 s of combat, the run's last fight before the exit.
	hit(120000, p, trash)
	swing(125000, trash, p)
	hit(129900, p, trash)
	lastCombat := int64(129900)
	if lastCombat+47 > lastCombat+c.PullGapMs {
		t.Fatal("fixture: exit must fall within PullGapMs of the last combat")
	}
	if ending == endOfFileAfterPull {
		return b.Bytes()
	}
	exit := lastCombat + 47
	line(exit, "ZONE_CHANGE", "0", fixture.Text(firstExit), "0")
	back := exit + c.ReentryGapMs + 60000
	if ending == exitCancelledByReentry {
		back = exit + c.ReentryGapMs/2
	}
	if ending == exitThenOutdoorBossThenSecondRun {
		// A world boss pulled outside: a full encounter with no zone line.
		warden := model.Actor{ID: "Creature-0-0-0-0-700009-00000009", Name: outdoorBoss, Flags: 0xa48}
		pull := exit + 600000
		line(pull, "ENCOUNTER_START", fixture.Number(700009), fixture.Text(outdoorBoss), "1", "40", "0")
		line(pull+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		hit(pull+29000, p, warden)
		swing(pull+30000, warden, p)
		line(pull+60000, "ENCOUNTER_END", fixture.Number(700009), fixture.Text(outdoorBoss), "1", "40", "1", "60000")
		back = exit + 4*3600000
	}
	line(back, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	encounter(back+1000, 700002)
	if ending == exitThenSecondRun || ending == exitThenOutdoorBossThenSecondRun {
		line(back+200000, "ZONE_CHANGE", "0", fixture.Text(secondExit), "0")
	}
	return b.Bytes()
}

// The last row of raw (with its line end) that names text.
func zoneExitLine(t *testing.T, raw []byte, text string) []byte {
	t.Helper()
	var found []byte
	for _, l := range bytes.SplitAfter(raw, []byte{'\n'}) {
		if bytes.Contains(l, []byte("  ZONE_CHANGE,")) && bytes.Contains(l, []byte(text)) {
			found = l
		}
	}
	if found == nil {
		t.Fatalf("fixture has no zone change to %q", text)
	}
	return found
}

// Fight types and partial flags of a night file, in night order.
func nightPullFlags(t *testing.T, night []byte) (types []string, partial []bool) {
	t.Helper()
	var n struct {
		Fights []struct {
			Type    string `json:"type"`
			Partial bool   `json:"partial"`
		} `json:"fights"`
	}
	if err := json.Unmarshal(night, &n); err != nil {
		t.Fatal(err)
	}
	for _, f := range n.Fights {
		types, partial = append(types, f.Type), append(partial, f.Partial)
	}
	return types, partial
}

// TRIM-PARTIAL-DIAGNOSIS: the zone-exit line that ends a run is the evidence
// that its last pull ended with the run, not with a cut log. The trim keeps it,
// so the trimmed night re-scores exactly like the source; the next run's gap
// starts after it.
func TestTrimKeepsZoneExitThatEndsTheRun(t *testing.T) {
	raw := zoneExitLog(t, exitThenSecondRun)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 || runs[0].Bosses != 1 || runs[1].Bosses != 1 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	types, partial := nightPullFlags(t, runs[0].Night.Bytes)
	if len(types) != 2 || types[1] != "pull" || partial[1] {
		t.Fatalf("fixture: source's last pull must be a complete trash pull: %v %v", types, partial)
	}
	exit, later := zoneExitLine(t, raw, firstExit), zoneExitLine(t, raw, secondExit)
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if err := trimmedNightEquivalent(runs[0], []Analysis{actual}); err != nil {
		t.Fatalf("run 0: %v", err)
	}
	if !bytes.HasSuffix(trimmed, exit) {
		t.Fatal("run 0: trimmed night does not end with the zone exit that ended the run")
	}
	if !bytes.Equal(trimmed, raw[:runs[0].offset+runs[0].length]) || runs[0].offset != 0 {
		t.Fatal("run 0: trimmed bytes are not the analysis range")
	}
	// The exit line belongs to run 0, so run 1's gap starts right after it.
	if runs[1].offset != int64(bytes.Index(raw, exit)+len(exit)) {
		t.Fatalf("run 1 starts at %d, not after run 0's exit line", runs[1].offset)
	}
	trimmed, actual = trimAndAnalyze(t, raw, runs[1])
	if err := trimmedNightEquivalent(runs[1], []Analysis{actual}); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	// Run 1's range never holds run 0's exit; the copy carries that line only
	// as zone context, right after the restored header (the parser state at
	// the range's start), so it re-reads outside as the source did.
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	rangeBytes := raw[runs[1].offset : runs[1].offset+runs[1].length]
	if bytes.Contains(rangeBytes, []byte(firstExit)) || !bytes.HasSuffix(trimmed, later) {
		t.Fatal("run 1: its range holds run 0's exit or lost its own")
	}
	if !bytes.Equal(trimmed, bytes.Join([][]byte{header, exit, rangeBytes}, nil)) {
		t.Fatal("run 1: trimmed copy is not header + zone context + range")
	}
	// Byte positions never reach the fight identity: run 1's fights hash the
	// same in the source and in its trimmed copy, where every offset moved.
	if len(actual.spans) != len(runs[1].spans) {
		t.Fatal("run 1: span count changed")
	}
	for i := range actual.spans {
		if actual.spans[i].Safety != runs[1].spans[i].Safety || actual.spans[i].ID != runs[1].spans[i].ID {
			t.Fatalf("run 1 fight %d: critical identity depends on byte positions", i)
		}
	}
}

// A re-entry within ReentryGapMs cancels the exit: one run, which goes on
// through the re-entry. The published range ends at the run's last consumed
// line, so a cancelled exit is kept only when the run's later lines carry it.
func TestTrimCancelledZoneExitRunsToTheRunsLastLine(t *testing.T) {
	raw := zoneExitLog(t, exitCancelledByReentry)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 1 || runs[0].Bosses != 2 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if err := trimmedNightEquivalent(runs[0], []Analysis{actual}); err != nil {
		t.Fatal(err)
	}
	end := bytes.LastIndex(raw, []byte("  ENCOUNTER_END,"))
	end += bytes.IndexByte(raw[end:], '\n') + 1
	if !bytes.Equal(trimmed, raw[:end]) {
		t.Fatal("trimmed night is not the run's fight lines")
	}
	// The same log cut before the second boss: the re-entry is now the run's
	// last line, so the range runs through the exit and the re-entry, and the
	// last trash pull ends at that exit as in the source.
	cut := bytes.Index(raw, []byte("  ENCOUNTER_START,"+string(fixture.Number(700002))))
	short := raw[:bytes.LastIndexByte(raw[:cut], '\n')+1]
	exit := zoneExitLine(t, short, firstExit)
	if !bytes.HasSuffix(short, append(append([]byte{}, exit...), zoneExitLine(t, short, "Synthetic Hall")...)) {
		t.Fatal("fixture: short log must end with the exit and the re-entry")
	}
	runs, err = Analyze(context.Background(), bytes.NewReader(short), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatalf("fixture: short runs=%d err=%v", len(runs), err)
	}
	if runs[0].offset != 0 || runs[0].length != int64(len(short)) {
		t.Fatal("the range does not end at the run's last line (the re-entry)")
	}
	_, actual = trimAndAnalyze(t, short, runs[0])
	if err := trimmedNightEquivalent(runs[0], []Analysis{actual}); err != nil {
		t.Fatal(err)
	}
}

// Without a zone exit the existing rule stands: a log that stops within
// PullGapMs of the last pull's combat was cut mid-pull, in the source and in
// the trimmed night alike.
func TestTrimEndOfFileAfterPullStaysPartial(t *testing.T) {
	raw := zoneExitLog(t, endOfFileAfterPull)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	types, partial := nightPullFlags(t, runs[0].Night.Bytes)
	if len(types) != 2 || types[1] != "pull" || !partial[1] {
		t.Fatalf("EOF after a pull is no longer partial: %v %v", types, partial)
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if err := trimmedNightEquivalent(runs[0], []Analysis{actual}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(trimmed, raw) {
		t.Fatal("trimmed night is not the whole run")
	}
}
