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

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func TestTrimEquivalenceRefusesLostLateOwnership(t *testing.T) {
	// The engine resolves ownership over the whole run, including a late summon
	// outside the last fight. The ruled night boundary cannot carry that suffix;
	// refusing it is required, not permission to publish a different score.
	var raw, summon []byte
	for _, line := range bytes.SplitAfter(preludePetLog(t), []byte{'\n'}) {
		if bytes.Contains(line, []byte("  SPELL_SUMMON,")) {
			summon = shiftedLog(t, line, 2*time.Minute)
			continue
		}
		if bytes.Contains(line, []byte("Synthetic Town")) {
			raw = append(raw, summon...)
		}
		raw = append(raw, line...)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 1 || runs[0].CoverageSum != 24 {
		t.Fatal("late-owner fixture invalid", err)
	}
	// The first canonical difference follows the coverage-detail switch: the
	// player's excludedParts when it is on (1.9.4), otherwise fight coverage.
	// The scoring refusal is unchanged either way.
	wantField := "players[0].fights[0].coverage"
	if result.CoverageDetailReady {
		wantField = "players[0].excludedParts"
	}
	trimmed, actual := trimAndAnalyze(t, raw, runs[0])
	if actual.CoverageSum != 0 {
		t.Fatal("fixture does not force a scoring difference")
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
