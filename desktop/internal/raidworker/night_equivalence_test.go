package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The engine resolves ownership over the whole run, including a late summon
// outside the last fight. Here a re-entry within ReentryGapMs cancels the zone
// exit and the summon follows it: still the same run, and now inside the range,
// which ends at the run's last consumed line (the summon). The trimmed night
// keeps the pet's owner and scores like the whole source. (dcf40ab refused
// this case: its range stopped at the last fight line, losing the summon.)
func TestTrimKeepsLateOwnershipAfterCancelledExit(t *testing.T) {
	raw, summon := lateOwnershipLog(t)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 1 || runs[0].CoverageSum != 51 { // lone tank, 1.9.11 C1/C2
		t.Fatal("late-owner fixture invalid", err)
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if !bytes.HasSuffix(trimmed, summon) || actual.CoverageSum != runs[0].CoverageSum {
		t.Fatal("the trimmed night lost the late summon or its owner's score")
	}
	if err := trimmedNightEquivalent(runs[0], []Analysis{actual}); err != nil {
		t.Fatal(err)
	}
	assertWholeNightEqual(t, runs[0], actual)
}

// preludePetLog whose summon follows a re-entry that cancelled the run's zone
// exit, past the last fight. Returns the log and the moved summon line.
func lateOwnershipLog(t *testing.T) (raw, late []byte) {
	t.Helper()
	var summon, exit []byte
	for _, line := range bytes.SplitAfter(preludePetLog(t), []byte{'\n'}) {
		if bytes.Contains(line, []byte("  SPELL_SUMMON,")) {
			summon = line
			continue
		}
		if bytes.Contains(line, []byte(`ZONE_CHANGE,0,"Synthetic Town",0`)) {
			exit = line
		}
		raw = append(raw, line...)
	}
	if !bytes.HasSuffix(raw, exit) || summon == nil {
		t.Fatal("fixture: the run must end with its zone exit")
	}
	reentry := time.Duration(rules(t).Scoring.Fights.ReentryGapMs/2) * time.Millisecond
	raw = append(raw, shiftedLog(t, bytes.Replace(exit, []byte(`ZONE_CHANGE,0,"Synthetic Town",0`), []byte(`ZONE_CHANGE,555,"Synthetic Hall",1`), 1), reentry)...)
	late = shiftedLog(t, summon, 400*time.Second+reentry+time.Second)
	return append(raw, late...), late
}

// The trim guard's refusal is named, persisted and backed off, and never names
// a player. The fixture is genuinely lossy under the last-consumed-line rule:
// a later file header (310 s on, far past PullGapMs) ends the run right after
// its final trash pull, with no exit. In the whole source the header's
// time closed that pull; the header is not the run's line, so the trimmed
// bytes end at the pull's last swing and read as a log cut mid-pull.
// (Ownership can no longer be lost this way: every line the run consumed,
// a late summon included, is inside the range.)
func TestTrimEquivalenceRefusalIsNamedAndBackedOff(t *testing.T) {
	plain := syntheticLog(t, true, false)
	header := plain[bytes.Index(plain, []byte("  COMBAT_LOG_VERSION,"))+2 : bytes.IndexByte(plain, '\r')]
	raw, fightLines := trashTailEndedBy(t, string(header))
	if !bytes.HasSuffix(raw, append(append([]byte{}, header...), "\r\n"...)) {
		t.Fatal("fixture: the run must end with the later header")
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatal("lossy-header fixture invalid", err)
	}
	if types, partial := nightPullFlags(t, runs[0].Night.Bytes); len(types) != 3 || partial[2] {
		t.Fatalf("fixture: the source's final trash pull must be complete: %v %v", types, partial)
	}
	wantField := "fights[2].partial"
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if !bytes.Equal(trimmed, fightLines) {
		t.Fatal("the header that ended the run entered the published range")
	}
	if _, partial := nightPullFlags(t, actual.Night.Bytes); !partial[2] {
		t.Fatal("fixture does not force a trimmed difference")
	}
	f := newFakeSite(t, raw, append(append([]byte{}, raw...), '\n'))
	f.expected, f.revision = sum(trimmed), actual.Revision
	c := mergeConfig(t, f)
	before := time.Now()
	var out bytes.Buffer
	s, err := Run(context.Background(), c, &out)
	if err == nil || !strings.Contains(err.Error(), "trimmed night differs from source") || s.Merged != 0 || f.starts != 0 || f.puts != 0 {
		t.Fatalf("different whole-night score was published: merged=%d starts=%d puts=%d error=%v", s.Merged, f.starts, f.puts, err)
	}
	var report struct {
		Failures []struct {
			Reason, Field string
			NextRetry     time.Time
		}
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Failures) != 1 || report.Failures[0].Reason != "trimmed night differs from source" || report.Failures[0].Field != wantField || report.Failures[0].NextRetry.Before(before.Add(time.Minute)) {
		t.Fatalf("missing named difference/backoff: %s", out.String())
	}
	if strings.Contains(out.String(), "SampleA-TestRealm") {
		t.Fatal("field diagnostic leaked a player key")
	}
	b, err := os.ReadFile(filepath.Join(c.StateDir, "failures.json"))
	if err != nil || !bytes.Contains(b, []byte(`"field":"`+wantField+`"`)) {
		t.Fatal("difference not persisted", err)
	}
	st, err := openState(c.StateDir)
	if err != nil || len(st.pending) != 0 {
		t.Fatal("guard allocated publication intent", err)
	}
	s, err = Run(context.Background(), c, io.Discard)
	if err != ErrRetry || len(s.Failures) != 1 || s.Failures[0].Attempts != 1 || f.starts != 0 {
		t.Fatal("restart did not honor guard backoff", err)
	}
}
