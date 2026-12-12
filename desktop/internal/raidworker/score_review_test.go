package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// مانع's A3 review: leasing (B2), run-level stops and the score job inputs.

// shadowSite is a fake site with n queued jobs and the app night stored.
func shadowSite(t *testing.T, n int, raws ...[]byte) (*fakeSite, *fakeScore) {
	t.Helper()
	if len(raws) == 0 {
		raws = [][]byte{syntheticLog(t, true, false)}
	}
	f := newFakeSite(t, raws...)
	z := withScore(f, n)
	z.stored = storedNight(t, raws[0])
	return f, z
}

// B2: the worker leases one job at a time (limit 1), so no job is leased
// before the worker can reach it.
func TestScoreLeasesOneJobAtATime(t *testing.T) {
	f, z := shadowSite(t, 3)
	s, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
	if e != nil {
		t.Fatal(e)
	}
	for _, l := range z.limits {
		if l != 1 {
			t.Fatalf("score/jobs limits %v, want 1 each", z.limits)
		}
	}
	if len(z.limits) != 4 || s.Score.Leased != 3 || s.Score.Done != 3 {
		t.Fatalf("limits %v summary %+v", z.limits, s.Score)
	}
	for _, j := range z.jobs {
		if j.attempts != 1 || j.status != "done" {
			t.Fatalf("job %+v", *j)
		}
	}
}

// B2: a job is leased only while the run has scoreJobFloor left. A run
// whose budget allows one job leases exactly one; the others spend no
// attempt. A run below the minimum leases none.
func TestScoreLeasesOnlyWithinBudget(t *testing.T) {
	defer func(n func() time.Time) { scoreNow = n }(scoreNow)
	var advance atomic.Int64
	scoreNow = func() time.Time { return time.Now().Add(time.Duration(advance.Load())) }
	f, z := shadowSite(t, 3)
	c := scoreConfig(t, f, ScoreShadow)
	c.Budget, c.RequestTimeout = 10*time.Minute, 55*time.Second // floor 5m
	// The first job takes (on the budget clock) seven minutes: 3m left.
	z.onResult = func() { advance.Store(int64(7 * time.Minute)) }
	s, e := Run(context.Background(), c, io.Discard)
	if e != nil {
		t.Fatal(e)
	}
	if z.calls["jobs"] != 1 || s.Score.Leased != 1 || z.jobs[0].attempts != 1 || z.jobs[1].attempts != 0 || z.jobs[2].attempts != 0 {
		t.Fatalf("leased beyond the budget: calls %v %+v", z.calls, s.Score)
	}
	// Below the minimum from the start: no lease at all.
	advance.Store(0)
	f2, z2 := shadowSite(t, 1)
	c2 := scoreConfig(t, f2, ScoreShadow)
	c2.Budget, c2.RequestTimeout = 3*time.Minute, 55*time.Second
	if _, e := Run(context.Background(), c2, io.Discard); e != nil {
		t.Fatal(e)
	}
	if z2.calls["jobs"] != 0 || z2.jobs[0].attempts != 0 {
		t.Fatalf("leased under the minimum budget: %v", z2.calls)
	}
}

// should-fix 1: a site without score/night (S-C.1 not live: 404 or 405)
// stops the score step for the run; the job is never settled failed, and no
// second job is leased. The run reports a protocol error. The job was
// started (score/source), so it is not released (B3): its lease runs out.
func TestScoreShadowWithoutNightRouteStopsUnsettled(t *testing.T) {
	for _, status := range []int{404, 405} {
		f, z := shadowSite(t, 2)
		z.nightStatus, z.releaseSupported = status, true
		s, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
		if e != ErrProtocol {
			t.Fatalf("%d: run error %v", status, e)
		}
		if len(z.results) != 0 || z.calls["jobs"] != 1 || z.calls["release"] != 0 || z.jobs[0].attempts != 1 || z.jobs[0].status != "running" || z.jobs[1].attempts != 0 {
			t.Fatalf("%d: results %v calls %v job %+v", status, z.results, z.calls, *z.jobs[0])
		}
		if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Code != "stored_night_unavailable" || s.Score.Jobs[0].Outcome != "left" || s.Score.Failed != 0 {
			t.Fatalf("%d: summary %+v", status, s.Score)
		}
	}
}

// should-fix 3: the run's score_config failing is run-level: the score step
// stops, the job is released unsettled, and no other job is leased.
func TestScoreConfigErrorStopsScoreStep(t *testing.T) {
	f, z := shadowSite(t, 2)
	z.releaseSupported = true
	f.scoreConfig = &fakeScoreConfig{status: 400, reply: []byte(`{"error":"invalid_control"}`)}
	s, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
	if e == nil || e == ErrAuth || e == ErrLocal {
		t.Fatalf("run error %v", e)
	}
	if len(z.results) != 0 || z.calls["jobs"] != 1 || z.calls["source"] != 0 || z.releases != 1 || z.jobs[0].attempts != 0 || s.Score.Failed != 0 {
		t.Fatalf("results %v calls %v %+v", z.results, z.calls, s.Score)
	}
}

// should-fix 5 (plan S-A merged-night rule): the prep comes from the
// composition's reference input, else the first input by rawHash that has
// one; not only from the job's raw.
func TestScorePrepFromReferenceElseFirstByRawHash(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	defer func(b func(io.ReadSeeker, []byte, cfg.Config, pipeline.Options) ([]pipeline.Night, error)) {
		buildNights = b
	}(buildNights)
	var got [][]byte
	real := buildNights
	buildNights = func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		got = append(got, prep)
		return real(r, prep, c, o)
	}
	reference := []byte("RelaxRaidDB = {\n}\n")
	other := []byte("RelaxRaidDB = {\n}\n\n")
	for _, tc := range []struct {
		name  string
		preps map[int][]byte
		job   int // index of the job's raw
		want  []byte
	}{
		// The job raw and the reference carry none: the other input's.
		{"reference_without_prep", map[int][]byte{1: other}, 0, other},
		// The job raw is the thin input; the reference (the complete
		// input) has its own prep, which wins.
		{"reference_prep_wins", map[int][]byte{0: reference, 1: other}, 1, reference},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got = nil
			f, z := shadowSite(t, 1, full, thin)
			z.preps = tc.preps
			z.jobs[0].raw = f.sources[tc.job].Manifest.RawHash
			if _, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard); e != nil {
				t.Fatal(e)
			}
			if len(got) != 1 || !bytes.Equal(got[0], tc.want) {
				t.Fatalf("prep given to the pipeline: %q, want %q", got, tc.want)
			}
		})
	}
}

// should-fix 6: the score path takes up to the site's 201 sources, refuses
// more as source_limit, and maps the site's 409 source_limit to it.
func TestScoreSourceCapIsTheSites(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	raws := [][]byte{full}
	for i := 0; i < 10; i++ {
		// Ten distinct logs: the site issues one source per raw hash.
		raws = append(raws, bytes.ReplaceAll(thin, []byte("Player-999-FA001ABC"), []byte(fmt.Sprintf("Player-999-FA%03dABC", 100+i))))
	}
	f, z := shadowSite(t, 1, raws...)
	if _, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard); e != nil {
		t.Fatal(e)
	}
	if len(z.results) != 1 || z.results[0]["outcome"] != "done" {
		t.Fatalf("11 sources: %v", z.results)
	}
	f2, z2 := shadowSite(t, 1, full)
	for len(f2.sources) < scoreMaxSources+1 {
		f2.sources = append(f2.sources, f2.sources[0])
	}
	if _, e := Run(context.Background(), scoreConfig(t, f2, ScoreShadow), io.Discard); e != nil {
		t.Fatal(e)
	}
	if len(z2.results) != 1 || z2.results[0]["error"] != "source_limit" {
		t.Fatalf("202 sources: %v", z2.results)
	}
	f3, z3 := shadowSite(t, 1, full)
	z3.sourceLimit = true
	if _, e := Run(context.Background(), scoreConfig(t, f3, ScoreShadow), io.Discard); e != nil {
		t.Fatal(e)
	}
	if len(z3.results) != 1 || z3.results[0]["error"] != "source_limit" {
		t.Fatalf("409 source_limit: %v", z3.results)
	}
}

// should-fix 7 (S2 survivor): the lease deadline uses the worker's clock and
// the site's leaseUntil with a skew tolerance. A site clock far ahead cannot
// lengthen the lease; one a minute behind does not shorten it.
func TestScoreLeaseDeadlineUnderSiteClockSkew(t *testing.T) {
	// Site 10 minutes ahead, a 20 s lease: leaseUntil reads 10m20s away, but
	// the lease ends 20 s after it was granted, inside the margin. No call
	// is made on it; it is handed back.
	f, z := shadowSite(t, 1)
	z.siteSkew, z.leaseFor, z.releaseSupported = 10*time.Minute, 20*time.Second, true
	if _, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard); e != ErrRetry {
		t.Fatal(e)
	}
	if z.calls["source"] != 0 || len(z.results) != 0 || z.releases != 1 {
		t.Fatalf("site ahead: used a lease past its end: %v", z.calls)
	}
	// Site one minute behind, an 80 s lease: leaseUntil reads 20 s away, yet
	// the lease really has 80 s. The worker uses it.
	f2, z2 := shadowSite(t, 1)
	z2.siteSkew, z2.leaseFor = -time.Minute, 80*time.Second
	if _, e := Run(context.Background(), scoreConfig(t, f2, ScoreShadow), io.Discard); e != nil {
		t.Fatal(e)
	}
	if len(z2.results) != 1 || z2.results[0]["outcome"] != "done" {
		t.Fatalf("site behind: %v calls %v", z2.results, z2.calls)
	}
}

// score_release as the amended contract's fixtures: the worker sends
// score-release-request.json's shape and accepts score-release-response.json.
func TestScoreReleaseMatchesContractFixtures(t *testing.T) {
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join("testdata", "score-publish", name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	request, response := read("score-release-request.json"), read("score-release-response.json")
	var want struct {
		JobID   string `json:"jobId"`
		Attempt int    `json:"attempt"`
	}
	if json.Unmarshal(request, &want) != nil {
		t.Fatal("request fixture")
	}
	var got []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		if r.URL.Path != workerBase+"score/release" {
			w.WriteHeader(404)
			return
		}
		w.Write(response)
	}))
	defer server.Close()
	c := newClient(configFor(t, server.URL), testToken)
	j := &ScoreJob{JobID: want.JobID, Attempt: want.Attempt, deadline: time.Now().Add(time.Hour)}
	ok, e := c.release(context.Background(), j)
	if e != nil || !ok || !jsonEqual(t, got, request) {
		t.Fatalf("release: ok=%t %v sent %s", ok, e, got)
	}
	if !j.deadline.IsZero() {
		t.Fatal("the lease was not dropped locally before release")
	}
}

// should-fix 2: score/night's 404 is told apart by its body. The contract's
// 404 {"error":"not_found"} means the job is gone: that job is dropped (no
// settle, no release) and the next one is scored. A 404 without that body
// (a framework page, or none) or a 405 is a missing route: the score step
// stops (stored_night_unavailable).
func TestScoreNightJobGoneVersusRouteMissing(t *testing.T) {
	f, z := shadowSite(t, 2)
	z.releaseSupported = true
	z.nightGone = z.jobs[0].id
	s, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
	if e != nil {
		t.Fatalf("job gone: run error %v", e)
	}
	if z.calls["release"] != 0 || len(z.results) != 1 || z.results[0]["jobId"] != z.jobs[1].id || z.results[0]["outcome"] != "done" || z.jobs[1].status != "done" {
		t.Fatalf("job gone: calls %v results %v", z.calls, z.results)
	}
	if len(s.Score.Jobs) != 2 || s.Score.Jobs[0].Outcome != "left" || s.Score.Done != 1 || s.Score.Failed != 0 {
		t.Fatalf("job gone: summary %+v", s.Score)
	}
	for _, c := range []struct {
		status int
		body   string
	}{{404, ""}, {404, "<!DOCTYPE html><title>404: This page could not be found.</title>"}, {404, `{"error":"unknown"}`}, {405, ""}} {
		f, z := shadowSite(t, 2)
		z.nightStatus, z.nightBody = c.status, []byte(c.body)
		s, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
		if e != ErrProtocol || z.calls["jobs"] != 1 || len(z.results) != 0 || z.jobs[1].attempts != 0 {
			t.Fatalf("%d %q: run %v calls %v results %v", c.status, c.body, e, z.calls, z.results)
		}
		if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Code != "stored_night_unavailable" {
			t.Fatalf("%d %q: summary %+v", c.status, c.body, s.Score)
		}
	}
}

// should-fix 3: the memory ceiling is the run's (memoryGuard.err stays set),
// so the job that meets it settles failed memory_ceiling_exceeded and the
// score step stops: no later job is leased (none would be settled failed for
// a ceiling it did not meet). The run reports the memory refusal.
func TestScoreMemoryCeilingStopsScoreStep(t *testing.T) {
	f, z := shadowSite(t, 3)
	prev := buildNights
	t.Cleanup(func() { buildNights = prev })
	buildNights = func(r io.ReadSeeker, _ []byte, _ cfg.Config, _ pipeline.Options) ([]pipeline.Night, error) {
		g, ok := r.(guardedFile)
		if !ok || guard(g.ctx) == nil {
			t.Fatal("no run memory guard")
		}
		guard(g.ctx).err = ErrMemory // as memoryGuard.check sets it
		return nil, ErrMemory
	}
	s, e := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
	if e != ErrMemory {
		t.Fatalf("run error %v", e)
	}
	if len(z.results) != 1 || z.results[0]["error"] != "memory_ceiling_exceeded" || z.results[0]["jobId"] != z.jobs[0].id {
		t.Fatalf("results %v", z.results)
	}
	if z.calls["jobs"] != 1 || z.jobs[1].attempts != 0 || z.jobs[2].attempts != 0 || s.Score.Failed != 1 || s.Score.Leased != 1 {
		t.Fatalf("later jobs touched: calls %v %+v", z.calls, s.Score)
	}
}
