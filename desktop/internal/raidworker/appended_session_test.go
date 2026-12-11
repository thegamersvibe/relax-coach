package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// otherSession is tailDeathLog written by another character (another
// logger, its own death), stamped shift from the first session.
func otherSession(t *testing.T, shift time.Duration, exit bool) []byte {
	t.Helper()
	b := tailDeathLog(t, true)
	b = bytes.ReplaceAll(b, []byte("Player-999-FA001ABC"), []byte("Player-999-FA002ABC"))
	b = bytes.ReplaceAll(b, []byte("SampleA-TestRealm"), []byte("SampleB-TestRealm"))
	if !exit {
		b = bytes.TrimSuffix(b, zoneExitLine(t, b, "Synthetic Town"))
	}
	return shiftedLog(t, b, shift)
}

// A second complete session (another logger) appended to the log, stamped
// earlier or later, never changes the night of the session before it, nor
// its own: every night the combined file gives (the analysis, the pipeline's
// night file and pack, the trimmed copy) has the content each session's
// night has alone, deaths included. Only the source file's size and hash
// differ. Review repro (r5): a session stamped a day earlier zeroed the
// first night's death. One shape is a /reload by the rules, whoever logs
// (fights.TestAppendedSessionKeepsEarlierRun): the first session ends in
// the instance and the second's header comes within ReentryGapMs after its
// last line. It is one night with both bosses and both deaths.
func TestAppendedSessionKeepsEarlierNight(t *testing.T) {
	for _, exitA := range []bool{false, true} {
		for _, shift := range []time.Duration{-24 * time.Hour, -time.Hour, -30 * time.Second, time.Second, 30 * time.Second, 62 * time.Second, 5 * time.Minute, 29 * time.Minute, 31 * time.Minute, 24 * time.Hour} {
			for _, exitB := range []bool{false, true} {
				t.Run(fmt.Sprintf("exitA-%t/shift-%s/exitB-%t", exitA, shift, exitB), func(t *testing.T) {
					a := tailDeathLog(t, true)
					if !exitA {
						a = bytes.TrimSuffix(a, zoneExitLine(t, a, "Synthetic Town"))
					}
					b := otherSession(t, shift, exitB)
					all := bytes.Join([][]byte{a, b}, nil)
					if reload := shift - 61550*time.Millisecond; !exitA && reload >= 0 && reload < 30*time.Minute {
						runs, err := Analyze(context.Background(), bytes.NewReader(all), rules(t))
						if err != nil || len(runs) != 1 || runs[0].Bosses != 2 || nightDeaths(t, runs[0].Night.Bytes) != 2 {
							t.Fatalf("runs=%d err=%v want the /reload reading: one night, both bosses and deaths", len(runs), err)
						}
						return
					}
					var alone []Analysis
					for _, raw := range [][]byte{a, b} {
						runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
						if err != nil || len(runs) != 1 || nightDeaths(t, runs[0].Night.Bytes) != 1 {
							t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
						}
						alone = append(alone, runs[0])
					}
					runs, err := Analyze(context.Background(), bytes.NewReader(all), rules(t))
					if err != nil || len(runs) != 2 {
						t.Fatalf("combined runs=%d err=%v, want the two sessions' nights", len(runs), err)
					}
					nights, err := pipeline.Build(bytes.NewReader(all), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
					if err != nil || len(nights) != 2 {
						t.Fatalf("pipeline nights=%d err=%v", len(nights), err)
					}
					for i, run := range runs {
						want := nightContent(t, alone[i].Night.Bytes)
						if run.NightID != alone[i].NightID || nightContent(t, run.Night.Bytes) != want {
							t.Fatalf("night %d: id %s deaths=%d, want %s deaths=%d as read alone", i, run.NightID, nightDeaths(t, run.Night.Bytes), alone[i].NightID, nightDeaths(t, alone[i].Night.Bytes))
						}
						if nightContent(t, nights[i].File.Bytes) != want || nights[i].Status != pipeline.StatusPublished || nights[i].PackError != "" {
							t.Fatalf("pipeline night %d: deaths=%d status=%s pack=%q, want the night as read alone", i, nightDeaths(t, nights[i].File.Bytes), nights[i].Status, nights[i].PackError)
						}
						_, reparsed := trimAndReparse(t, all, run)
						if err := trimmedNightEquivalent(run, reparsed); err != nil {
							t.Fatalf("night %d trim: %v", i, err)
						}
					}
				})
			}
		}
	}
}
