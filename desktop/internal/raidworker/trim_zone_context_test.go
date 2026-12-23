package raidworker

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// trimNight plus a re-parse of its output, returning every run the trimmed
// copy holds (trimAndAnalyze stops on more than one).
func trimAndReparse(t *testing.T, raw []byte, a Analysis) ([]byte, []Analysis) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "source.log")
	if err := os.WriteFile(src, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path, err := trimNight(context.Background(), dir, src, a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(b), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	return b, runs
}

// The two-raid fixture: run 0 ends with its zone exit (its last line), run 1's
// range starts right after it. Checks the source's own reading of the gap.
func twoRaidSource(t *testing.T, ending zoneExitEnding) (raw []byte, runs []Analysis, exit []byte) {
	t.Helper()
	raw = zoneExitLog(t, ending)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 || runs[0].Bosses != 1 || runs[1].Bosses != 1 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	for i, run := range runs {
		if bytes.Contains(run.Night.Bytes, []byte(outdoorBoss)) {
			t.Fatalf("fixture: source night %d holds the outdoor encounter", i)
		}
	}
	exit = zoneExitLine(t, raw, firstExit)
	if runs[1].offset != int64(bytes.Index(raw, exit)+len(exit)) {
		t.Fatal("fixture: run 1's range must start right after run 0's exit line")
	}
	gap := raw[runs[1].offset : runs[1].offset+runs[1].length]
	if outdoor := bytes.Contains(gap, []byte(outdoorBoss)); outdoor != (ending == exitThenOutdoorBossThenSecondRun) {
		t.Fatalf("fixture: outdoor encounter in run 1's range = %v", outdoor)
	}
	return raw, runs, exit
}

// buiden's case on PR 139: a complete outdoor boss encounter lies between raid
// 1's zone exit and raid 2's zone-in. The exit (raid 1's last line) is what put
// the whole source's parser outside, so it ignored the encounter. Raid 2's
// trimmed copy is re-read with that zone state restored, as the file header
// is: one run, the source's night and score. The control (no outdoor
// encounter) reads the same before and after the restore. Under S2 (R9) the
// copy skips the gap and starts at raid 2's zone-in; the gap must hold the
// outdoor encounter in the source, and the copy must not.
func TestTrimLaterRaidAfterOutdoorBossKeepsSourceNight(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending zoneExitEnding
	}{
		{"outdoor_boss", exitThenOutdoorBossThenSecondRun},
		{"control", exitThenSecondRun},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, runs, _ := twoRaidSource(t, tc.ending)
			trimmed, reparsed := trimAndReparse(t, raw, runs[1])
			if err := trimmedNightEquivalent(runs[1], reparsed); err != nil {
				t.Fatalf("run 1: %v (trimmed copy parses as %d runs)", err, len(reparsed))
			}
			actual := reparsed[0]
			assertWholeNightEqual(t, runs[1], actual)
			if actual.CoverageSum != runs[1].CoverageSum || actual.CoverageCount != runs[1].CoverageCount || actual.Bosses != runs[1].Bosses {
				t.Fatal("run 1: trimmed night scores differently")
			}
			if len(actual.spans) != len(runs[1].spans) {
				t.Fatal("run 1: span count changed")
			}
			for i := range actual.spans {
				if actual.spans[i].Safety != runs[1].spans[i].Safety || actual.spans[i].ID != runs[1].spans[i].ID {
					t.Fatalf("run 1 fight %d: critical identity changed", i)
				}
			}
			if bytes.Contains(actual.Night.Bytes, []byte(outdoorBoss)) {
				t.Fatal("the outdoor encounter entered raid 2's night")
			}
			zoneIn := raid2ZoneIn(t, raw)
			if !bytes.HasSuffix(trimmed, raw[zoneIn:runs[1].offset+runs[1].length]) {
				t.Fatal("run 1: trimmed copy does not end with its range from raid 2's zone-in")
			}
			if tc.ending == exitThenOutdoorBossThenSecondRun {
				if !bytes.Contains(raw[runs[1].offset:zoneIn], []byte(outdoorBoss)) {
					t.Fatal("fixture: the outdoor encounter must lie in raid 2's gap")
				}
				if bytes.Contains(trimmed, []byte(outdoorBoss)) {
					t.Fatal("run 1: the S2 copy holds the outdoor encounter")
				}
			} else if int64(zoneIn) != runs[1].offset {
				t.Fatal("fixture: the control has no gap lines")
			}
		})
	}
}

// The restore itself: like the governing header, the zone-exit line that set
// the outside state before the night's range is copied, unchanged, ahead of the
// range as context. It is not part of the range (run 0 owns it as its last
// line), so the published copy is header + exit + range, in that order.
// Under S2 (R9) the range part starts at raid 2's zone-in: header + exit +
// raw[zoneIn : range end]. The control has no gap lines, so it is unchanged.
func TestTrimPrependsZoneExitContextAfterHeader(t *testing.T) {
	for _, ending := range []zoneExitEnding{exitThenSecondRun, exitThenOutdoorBossThenSecondRun} {
		raw, runs, exit := twoRaidSource(t, ending)
		want := s2Layout(t, raw, exit, runs[1])
		if ending == exitThenSecondRun {
			header := raw[:bytes.IndexByte(raw, '\n')+1]
			if !bytes.Equal(want, bytes.Join([][]byte{header, exit, raw[runs[1].offset : runs[1].offset+runs[1].length]}, nil)) {
				t.Fatal("fixture: the control's S2 layout must be its old header + exit + range")
			}
		}
		trimmed, _ := trimAndReparse(t, raw, runs[1])
		if !bytes.Equal(trimmed, want) {
			t.Fatalf("ending %d: trimmed copy is not header + zone exit + range from raid 2's zone-in", ending)
		}
		// Run 0 (range from byte 0) needs no context: its bytes are its range.
		first, _ := trimAndReparse(t, raw, runs[0])
		if !bytes.Equal(first, raw[:runs[0].length]) || runs[0].offset != 0 {
			t.Fatalf("ending %d: run 0 gained context bytes", ending)
		}
	}
}

// The start of the line holding raw[i].
func lineStart(raw []byte, i int) int { return bytes.LastIndexByte(raw[:i], '\n') + 1 }

// The start of raid 2's instance zone-in (instance 555), read from the raw
// bytes, not from trimNight: under S2 (R9) the copy's range starts here.
func raid2ZoneIn(t *testing.T, raw []byte) int {
	t.Helper()
	i := bytes.LastIndex(raw, []byte(`ZONE_CHANGE,555,`))
	if i < 0 {
		t.Fatal("fixture: no zone-in to raid 2")
	}
	return lineStart(raw, i)
}

// The S2 copy of a later run (R9): header + the zone-exit context + the raw
// bytes from raid 2's zone-in to the range's end.
func s2Layout(t *testing.T, raw, exit []byte, run Analysis) []byte {
	t.Helper()
	zoneIn := int64(raid2ZoneIn(t, raw))
	if zoneIn < run.offset || zoneIn >= run.offset+run.length {
		t.Fatal("fixture: raid 2's zone-in must lie in its range")
	}
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	return bytes.Join([][]byte{header, exit, raw[zoneIn : run.offset+run.length]}, nil)
}

// Only an outside state is restored, and only the state at the range's start:
// a re-entry that cancelled the exit (inside again), or a later file header
// (state reset), leaves no context, so the copy is header + range.
func TestTrimRestoresOnlyAnOutsideState(t *testing.T) {
	t.Run("reentry_cancelled_exit", func(t *testing.T) {
		raw, _, _ := lastLineLog(t, cancelledExitThenOtherInstance)
		runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
		if err != nil || len(runs) != 2 || !bytes.Contains(raw[:runs[1].offset], []byte(townZone)) {
			t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
		}
		header := raw[:bytes.IndexByte(raw, '\n')+1]
		trimmed, reparsed := trimAndReparse(t, raw, runs[1])
		if err := trimmedNightEquivalent(runs[1], reparsed); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(trimmed, append(append([]byte{}, header...), raw[runs[1].offset:runs[1].offset+runs[1].length]...)) {
			t.Fatal("a cancelled exit was restored as context")
		}
	})
	t.Run("header_after_exit", func(t *testing.T) {
		// Run 0 ends with its exit. A later session's header opens run 1,
		// whose lines carry no zone change (its instance is inferred) and
		// which another instance's zone-in ends; run 2 follows.
		first, firstRuns, _ := twoRaidSource(t, exitThenSecondRun)
		a := first[:firstRuns[1].offset]
		b := secondNightLog(t, zoneExitLog(t, endOfFileAfterPull))
		zoneIn := bytes.Index(b, []byte(`ZONE_CHANGE,555,`))
		b = append(append([]byte{}, b[:lineStart(b, zoneIn)]...), b[zoneIn+bytes.IndexByte(b[zoneIn:], '\n')+1:]...)
		c := bytes.ReplaceAll(zoneExitLog(t, exitThenSecondRun), []byte("Player-999-FA001ABC"), []byte("Player-999-FA003ABC"))
		c = shiftedLog(t, c, 48*time.Hour)
		c = bytes.ReplaceAll(c, []byte(`ZONE_CHANGE,555,"Synthetic Hall"`), []byte(`ZONE_CHANGE,556,"Synthetic Crypt"`))
		c = bytes.ReplaceAll(c, []byte(`,"40","555"`), []byte(`,"40","556"`))
		c = c[lineStart(c, bytes.LastIndex(c, []byte(`ZONE_CHANGE,556,`))):]
		src := bytes.Join([][]byte{a, b, c}, nil)
		runs, err := Analyze(context.Background(), bytes.NewReader(src), rules(t))
		if err != nil || len(runs) != 3 {
			t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
		}
		later := src[len(a) : len(a)+bytes.IndexByte(b, '\n')+1]
		if runs[2].offset <= int64(len(a)+len(later)) || bytes.Contains(src[len(a):runs[2].offset], []byte("ZONE_CHANGE")) {
			t.Fatal("fixture: the later header and run 1 (no zone line) must lie before run 2's range")
		}
		trimmed, reparsed := trimAndReparse(t, src, runs[2])
		if err := trimmedNightEquivalent(runs[2], reparsed); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(trimmed, append(append([]byte{}, later...), src[runs[2].offset:runs[2].offset+runs[2].length]...)) {
			t.Fatal("a zone exit before a later header was restored as context")
		}
	})
}

// Through the worker: raid 2 of the two-raid source publishes (as it did before
// the trim ended raid 1 at its exit), with the source's night, and its
// published bytes are header + exit + its range from raid 2's zone-in (S2, R9).
func TestLaterRaidAfterOutdoorBossPublishes(t *testing.T) {
	raw, runs, exit := twoRaidSource(t, exitThenOutdoorBossThenSecondRun)
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	want := s2Layout(t, raw, exit, runs[1])
	if !bytes.Contains(raw[runs[1].offset:raid2ZoneIn(t, raw)], []byte(outdoorBoss)) || bytes.Contains(want, []byte(outdoorBoss)) {
		t.Fatal("fixture: the outdoor encounter must lie in the gap and outside the S2 copy")
	}
	// Raid 2 on its own (header, zone-in, boss, exit): the night the site asks for.
	alone := append(append([]byte{}, header...), raw[lineStart(raw, bytes.LastIndex(raw, []byte(`ZONE_CHANGE,555,`))):]...)
	f := newFakeSite(t, alone, withNextSession(t, raw))
	if f.night != runs[1].NightID {
		t.Fatal("fixture: raid 2 alone is not the source's second night")
	}
	sharedNightSource(t, f, raw, []string{runs[0].NightID, runs[1].NightID})
	c := outputConfig(t, f, newNightOutputStore(), want)
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 {
		t.Fatalf("raid 2 after an outdoor boss was not published: %+v %v", s, err)
	}
	assertNightOutput(t, f, want, []byte(nextSession), []string{f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash})
	published := Analysis{Night: runs[1].Night}
	published.Night.Bytes = unzipForTest(t, f.blobs["/put/draft/read"])
	assertWholeNightEqual(t, runs[1], published)
}
