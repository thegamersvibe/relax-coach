package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// nightDeaths counts the player deaths a night file lists.
func nightDeaths(t *testing.T, night []byte) int {
	t.Helper()
	var doc struct {
		Players map[string]struct{ Deaths []json.RawMessage }
	}
	if err := json.Unmarshal(night, &doc); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range doc.Players {
		n += len(p.Deaths)
	}
	return n
}

// nightContent is a night file without the fields that describe the file it
// was read from (its size and hash), which an appended session changes.
func nightContent(t *testing.T, night []byte) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(night, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "sourceLog")
	delete(doc, "contentHash")
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runClock is the one run's end (from the log's first line) and the player
// deaths outside it, as fights.Build reads raw.
func runClock(t *testing.T, raw []byte) (end, outside int64) {
	t.Helper()
	var report logfmt.ParseReport
	var events []model.Event
	for e := range logfmt.Decode(bytes.NewReader(raw), &report) {
		events = append(events, e)
	}
	r, err := fights.Build(events, pipeline.FightParams(rules(t)))
	if err != nil || len(r.Runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(r.Runs), err)
	}
	return r.Runs[0].EndMs - events[0].TimeMs, r.PlayerDeathsOutsideRuns
}

// earlyExitLog is tailDeathLog with the boss's last swing and the death moved
// 2 s earlier (59.5 s, before the END at 61 s, which the START at 1 s plus
// the server's 60 s fight length corroborates) and the zone exit at exitMs.
func earlyExitLog(t *testing.T, damage bool, exitMs int64) []byte {
	t.Helper()
	base := tailDeathLog(t, damage)
	var prefix, end, swing, death []byte
	for _, l := range bytes.SplitAfter(base, []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
			end = l
		case bytes.Contains(l, []byte("19:01:01.500")):
			swing = shiftedLog(t, l, -2*time.Second)
		case bytes.Contains(l, []byte(" UNIT_DIED,")):
			death = shiftedLog(t, l, -2*time.Second)
		case bytes.Contains(l, []byte("Synthetic Town")):
		default:
			prefix = append(prefix, l...)
		}
	}
	exit := shiftedLog(t, zoneExitLine(t, base, "Synthetic Town"), time.Duration(exitMs-400000)*time.Millisecond)
	return bytes.Join([][]byte{prefix, swing, death, end, exit}, nil)
}

// A zone exit stamped more than PullGapMs before a boss's END (which the
// server's fight length corroborates) does not roll the run back: the death
// before the END stays in the run, the night, its pack and its trimmed copy.
// Review repro (r5): at 50,999 ms (10,001 ms before the END) the run ended at
// the exit and the night lost the death.
func TestEarlyStampedExitKeepsCorroboratedDeath(t *testing.T) {
	for _, tc := range []struct {
		name string
		exit int64
		end  int64
	}{
		{"quiet-normal", 400000, 400000},
		{"slightly-early", 60500, 61000},
		{"exact-gap", 51000, 61000},
		{"gap-plus-one", 50999, 61000},
		{"a-day-early", 61000 - 86400000, 61000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := earlyExitLog(t, true, tc.exit)
			end, outside := runClock(t, raw)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(runs), err)
			}
			_, reparsed := trimAndReparse(t, raw, runs[0])
			guard := trimmedNightEquivalent(runs[0], reparsed)
			if end != tc.end || outside != 0 || nightDeaths(t, runs[0].Night.Bytes) != 1 || packDeaths(t, raw) != 1 || guard != nil {
				t.Fatalf("end=%d outside=%d night deaths=%d pack deaths=%d trim=%v want end %d and the death in the night", end, outside, nightDeaths(t, runs[0].Night.Bytes), packDeaths(t, raw), guard, tc.end)
			}
		})
	}
}

// The worker publishes that night with its death (review repro r5).
func TestEarlyStampedExitPublishesDeath(t *testing.T) {
	full, thin := earlyExitLog(t, true, 50999), earlyExitLog(t, false, 50999)
	f := newFakeSite(t, full, thin)
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	starts, _, finishes := f.published()
	if err != nil || starts != 1 || finishes != 1 || s.Merged != 1 {
		t.Fatalf("merged=%d starts=%d finishes=%d err=%v", s.Merged, starts, finishes, err)
	}
	requireEmptyExtras(t, f.packJSON)
	if d := nightDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"])); d != 1 {
		t.Fatalf("published draft deaths=%d want 1", d)
	}
}
