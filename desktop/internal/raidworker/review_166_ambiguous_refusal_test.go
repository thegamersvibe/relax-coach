package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"testing"
)

// #166 B1: a source whose run for the night has an ambiguous clock
// (fights.Run.AmbiguousClock, the app pipeline refuses it) fails the worker
// job. It is never reported dropped while the night publishes from the other
// loggers without it.

// ambiguousPair: a clean log and an ambiguous one for the same night (the
// sparse boss with an earlier-stamped zone exit keeps its night id), and a
// second clean log of that night (another pull gap) for the control.
func ambiguousPair(t *testing.T) (clean, ambiguous, clean2 []byte, id string) {
	t.Helper()
	v := bVariant{name: "sparse-body", sparse: true}
	clean, ambiguous, clean2 = bLog(t, v, 60000, "none", false), bLog(t, v, 60000, "exit-earlier", false), bLog(t, v, 11000, "none", false)
	a, err := Analyze(context.Background(), bytes.NewReader(clean), rules(t))
	if err != nil || len(a) != 1 {
		t.Fatal(err, len(a))
	}
	b, err := Analyze(context.Background(), bytes.NewReader(clean2), rules(t))
	if err != nil || len(b) != 1 || b[0].NightID != a[0].NightID {
		t.Fatal("control logs are not one night", err)
	}
	all, err := analyze(context.Background(), bytes.NewReader(ambiguous), rules(t), defaultMemoryBytes)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's premise: the ambiguous log names the same night.
	if got := bProbe(t, "ambiguous", ambiguous, false); len(got.Refused) != 1 || got.Refused[0].ID != a[0].NightID || got.Refused[0].Status != "refused" {
		t.Fatalf("fixture: %+v (worker analyses %d)", got, len(all))
	}
	return clean, ambiguous, clean2, a[0].NightID
}

// ambiguousSite serves raws as the night's input sources; the expected output
// is the trimmed night of the source the worker would choose.
func ambiguousSite(t *testing.T, id string, raws ...[]byte) *fakeSite {
	t.Helper()
	f := newFakeSite(t, syntheticLog(t, true, false))
	f.night, f.sources = id, nil
	var best Analysis
	var bestRaw []byte
	for i, raw := range raws {
		m, z := fixtureManifest(raw)
		m.NightIDs = []string{id}
		path := fmt.Sprintf("/source/amb%d", i)
		f.blobs[path] = z[0]
		f.sources = append(f.sources, Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: path, SignedURL: f.server.URL + path}}})
		rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range rr {
			if a.matches(id) && (bestRaw == nil || a.better(best)) {
				best, bestRaw = a, raw
			}
		}
	}
	if bestRaw != nil {
		trim, re := trimAndReparse(t, bestRaw, best)
		if len(re) != 1 {
			t.Fatal("control trim")
		}
		f.expected, f.revision = sum(trim), re[0].Revision
	}
	return f
}

// Two clean loggers meet the merge's two verified sources without the third:
// today that night publishes and the ambiguous log is reported dropped.
func TestAmbiguousSourceRefusesMerge(t *testing.T) {
	clean, ambiguous, clean2, id := ambiguousPair(t)
	for _, order := range []string{"ambiguous-last", "ambiguous-first", "ambiguous-alone"} {
		t.Run(order, func(t *testing.T) {
			raws := [][]byte{clean, clean2, ambiguous}
			switch order {
			case "ambiguous-first":
				raws = [][]byte{ambiguous, clean, clean2}
			case "ambiguous-alone":
				raws = [][]byte{clean, ambiguous}
			}
			f := ambiguousSite(t, id, raws...)
			s, e := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
			starts, puts, finishes := f.published()
			if e == nil || e.Error() != "ambiguous_run_clock" {
				t.Fatalf("run error %v, want ambiguous_run_clock (merged=%d starts=%d finishes=%d dropped=%v)", e, s.Merged, starts, finishes, s.DroppedSources)
			}
			if starts != 0 || puts != 0 || finishes != 0 || s.Merged != 0 || len(f.reports) != 0 {
				t.Fatalf("published: merged=%d starts=%d puts=%d finishes=%d reports=%v", s.Merged, starts, puts, finishes, f.reports)
			}
			if s.Dropped != 0 || len(s.DroppedSources) != 0 {
				t.Fatalf("the ambiguous source was dropped: %v", s.DroppedSources)
			}
			if len(s.Failures) != 1 || s.Failures[0].NightID != id || s.Failures[0].Reason != "ambiguous_run_clock" || len(s.Failures[0].DroppedHashes) != 0 {
				t.Fatalf("failures: %+v", s.Failures)
			}
		})
	}
}

func TestAmbiguousSourceRefusesScoreJob(t *testing.T) {
	clean, ambiguous, _, id := ambiguousPair(t)
	for _, order := range []string{"ambiguous-last", "ambiguous-first"} {
		t.Run(order, func(t *testing.T) {
			raws := [][]byte{clean, ambiguous}
			if order == "ambiguous-first" {
				raws = [][]byte{ambiguous, clean}
			}
			f := ambiguousSite(t, id, raws...)
			z := withScore(f, 1)
			z.publishEnabled = true
			s, e := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard)
			if z.published != nil || z.calls["publish"] != 0 || z.calls["finish"] != 0 || s.Score.Published != 0 {
				t.Fatalf("published: calls=%v results=%v summary=%+v err=%v", z.calls, z.results, s.Score, e)
			}
			if len(z.results) != 1 || z.results[0]["outcome"] != "failed" || z.results[0]["error"] != "ambiguous_run_clock" || z.jobs[0].lastError != "ambiguous_run_clock" || s.Score.Failed != 1 {
				t.Fatalf("settled: results=%v status=%s err=%v", z.results, z.jobs[0].status, e)
			}
		})
	}
}

// Control: two clean sources of the same night still publish.
func TestAmbiguousControlCleanSourcesPublish(t *testing.T) {
	clean, _, clean2, id := ambiguousPair(t)
	f := ambiguousSite(t, id, clean, clean2)
	s, e := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	if starts, _, finishes := f.published(); e != nil || s.Merged != 1 || starts != 1 || finishes != 1 || s.Dropped != 0 {
		t.Fatalf("merge: err=%v merged=%d starts=%d finishes=%d dropped=%v", e, s.Merged, starts, finishes, s.DroppedSources)
	}
	for _, r := range f.reports {
		if r.Status != "verified" {
			t.Fatalf("reports %v", f.reports)
		}
	}
	g := ambiguousSite(t, id, clean, clean2)
	z := withScore(g, 1)
	z.publishEnabled = true
	sc, e := Run(context.Background(), scoreConfig(t, g, ScorePublish), io.Discard)
	if e != nil || z.published == nil || sc.Score.Published != 1 || z.jobs[0].status != "done" {
		t.Fatalf("score: err=%v calls=%v results=%v summary=%+v", e, z.calls, z.results, sc.Score)
	}
}

// The readers after a source's candidate never take an ambiguous run: the
// composed re-analysis (firstMatch) and the trimmed-output check.
func TestAmbiguousRunNeverPassesTrimOrComposition(t *testing.T) {
	clean, ambiguous, _, id := ambiguousPair(t)
	all, err := analyze(context.Background(), bytes.NewReader(ambiguous), rules(t), defaultMemoryBytes)
	if err != nil {
		t.Fatal(err)
	}
	var amb *Analysis
	for i := range all {
		if all[i].matches(id) {
			amb = &all[i]
		}
	}
	if amb == nil || !amb.Ambiguous {
		t.Fatalf("the ambiguous log has no ambiguous run for the night: %+v", all)
	}
	if rr, err := Analyze(context.Background(), bytes.NewReader(ambiguous), rules(t)); err != nil || len(rr) != len(all)-1 {
		t.Fatalf("Analyze kept the ambiguous run: %d of %d, %v", len(rr), len(all), err)
	}
	if e := trimmedNightEquivalent(*amb, []Analysis{*amb}); e != ErrNightIdentity {
		t.Fatalf("an ambiguous trimmed run passed the trim check: %v", e)
	}
	if m := firstMatch([]Analysis{*amb}, id); m != nil {
		t.Fatal("the composition took an ambiguous run")
	}
	c, err := Analyze(context.Background(), bytes.NewReader(clean), rules(t))
	if err != nil || len(c) != 1 {
		t.Fatal(err)
	}
	if m := firstMatch([]Analysis{*amb, c[0]}, id); m == nil || m.Ambiguous || m.RawHash != c[0].RawHash {
		t.Fatalf("firstMatch: %+v", m)
	}
	if e := trimmedNightEquivalent(c[0], []Analysis{*amb, c[0]}); e != nil {
		t.Fatalf("a clean trimmed run beside an ambiguous one: %v", e)
	}
}
