package raidworker

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// مانع's A3 round 2, B3: score_release only before a job starts (its first
// score/source call). A started job that runs out of the run budget settles
// failed budget_exhausted, which spends its attempt: 0035 requeues it behind
// its kept lease end while attempts < 3 and fails it for good on the third.
// The fake site models 0035's lease order (created_at: the order of
// z.jobs), its attempts, the kept lease end of a failed settle and release.

// oversizedBuild makes job id's build outlast any run budget, as a night of
// 201 large sources would: it reads the log until the run's context ends
// (guardedFile then answers ErrBudget). Other jobs build normally.
func oversizedBuild(t *testing.T, z *fakeScore, id string) {
	t.Helper()
	prev := buildNights
	t.Cleanup(func() { buildNights = prev })
	buildNights = func(r io.ReadSeeker, prep []byte, rc cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		if z.sourceJob != id {
			return prev(r, prep, rc, o)
		}
		b := make([]byte, 1)
		for {
			if _, e := r.Seek(0, io.SeekStart); e != nil {
				return nil, e
			}
			if _, e := r.Read(b); e != nil && e != io.EOF {
				return nil, e
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// shortRunConfig is a run whose real budget is two seconds (the oversized
// build ends with it) while the score step's budget clock sees ten minutes
// more, so the start floor never stops these runs.
func shortRunConfig(t *testing.T, f *fakeSite) Config {
	t.Helper()
	prev := scoreNow
	t.Cleanup(func() { scoreNow = prev })
	scoreNow = func() time.Time { return time.Now().Add(-10 * time.Minute) }
	c := scoreConfig(t, f, ScoreShadow)
	c.Budget = 2 * time.Second
	return c
}

// B3 (a), the loop: an oversized job queued ahead of a normal one never
// holds the queue. Its first run spends its attempt (settled failed
// budget_exhausted, requeued behind its kept lease end), so the next run
// leases and scores the normal job. Releasing the started job instead would
// make it the oldest leasable job again, every run.
func TestScoreOversizedJobDoesNotStarveTheQueue(t *testing.T) {
	f, z := shadowSite(t, 2)
	z.releaseSupported = true
	oversized, normal := z.jobs[0], z.jobs[1]
	oversizedBuild(t, z, oversized.id)
	c := shortRunConfig(t, f)
	for run := 1; run <= 2 && normal.status != "done"; run++ {
		if run == 2 {
			// Room for the normal job even on a loaded machine; a
			// re-leased oversized job would still use all of it.
			c.Budget = 20 * time.Second
		}
		_, _ = Run(context.Background(), c, io.Discard)
	}
	if normal.status != "done" || normal.attempts != 1 {
		t.Fatalf("the normal job behind the oversized one was not scored within 2 runs: normal %+v oversized %+v releases %d", *normal, *oversized, z.releases)
	}
	if z.releases != 0 || oversized.attempts != 1 || oversized.status != "queued" || oversized.lastError != "budget_exhausted" {
		t.Fatalf("oversized job: %+v releases %d results %v", *oversized, z.releases, z.results)
	}
}

// B3 (b), the attempts: the oversized job goes to attempts 1, 2, 3, each
// settled failed budget_exhausted and never released, then is terminal
// (failed budget_exhausted, 0035:202-203) and is never leased again.
func TestScoreBudgetExhaustedSpendsAttemptsThenTerminal(t *testing.T) {
	f, z := shadowSite(t, 1)
	z.releaseSupported = true
	j := z.jobs[0]
	oversizedBuild(t, z, j.id)
	c := shortRunConfig(t, f)
	for attempt := 1; attempt <= 3; attempt++ {
		s, e := Run(context.Background(), c, io.Discard)
		if e != ErrBudget {
			t.Fatalf("attempt %d: run error %v", attempt, e)
		}
		want := map[bool]string{false: "queued", true: "failed"}[attempt == 3]
		if j.attempts != attempt || j.status != want || j.lastError != "budget_exhausted" {
			t.Fatalf("attempt %d: job %+v", attempt, *j)
		}
		if z.releases != 0 || s.Score.Released != 0 {
			t.Fatalf("attempt %d: a started job was released (%d)", attempt, z.releases)
		}
		r := z.results[len(z.results)-1]
		if len(z.results) != attempt || r["outcome"] != "failed" || r["error"] != "budget_exhausted" || r["attempt"] != attempt {
			t.Fatalf("attempt %d: results %v", attempt, z.results)
		}
		if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Outcome != "failed" || s.Score.Jobs[0].Code != "budget_exhausted" || s.Score.Failed != 1 {
			t.Fatalf("attempt %d: summary %+v", attempt, s.Score)
		}
		j.leaseUntil = time.Now().Add(-time.Second) // the kept lease end passes
	}
	sources := z.calls["source"]
	if _, e := Run(context.Background(), c, io.Discard); e != nil || z.calls["source"] != sources || len(z.results) != 3 || j.status != "failed" {
		t.Fatalf("the terminal job was leased again: %v %v %+v", e, z.calls, *j)
	}
}

// B3, the start floor: a job is leased, and started, only while the run has
// at least scoreStartFloor (5 minutes) left. Below it before the lease, no
// job is leased (even when four request timeouts would fit). Below it after
// the lease, before score/source, the job is released unstarted (no attempt
// spent) and the score step ends for the run.
func TestScoreStartFloorReleasesUnstarted(t *testing.T) {
	prev := scoreNow
	t.Cleanup(func() { scoreNow = prev })
	var advance atomic.Int64
	scoreNow = func() time.Time { return time.Now().Add(time.Duration(advance.Load())) }

	// Four minutes left at the lease: above 4 x RequestTimeout, below the floor.
	f, z := shadowSite(t, 1)
	z.releaseSupported = true
	c := scoreConfig(t, f, ScoreShadow)
	c.Budget, c.RequestTimeout = 10*time.Minute, 10*time.Second
	advance.Store(int64(6 * time.Minute))
	if _, e := Run(context.Background(), c, io.Discard); e != nil {
		t.Fatal(e)
	}
	if z.calls["jobs"] != 0 || z.jobs[0].attempts != 0 {
		t.Fatalf("leased under the start floor: %v %+v", z.calls, *z.jobs[0])
	}

	// Ample budget at the lease; four minutes left by the time it would start.
	advance.Store(0)
	f2, z2 := shadowSite(t, 2)
	z2.releaseSupported = true
	z2.onLease = func() { advance.Store(int64(6 * time.Minute)) }
	c2 := scoreConfig(t, f2, ScoreShadow)
	c2.Budget, c2.RequestTimeout = 10*time.Minute, 10*time.Second
	s, e := Run(context.Background(), c2, io.Discard)
	if e != nil {
		t.Fatal(e)
	}
	if z2.calls["source"] != 0 || z2.calls["jobs"] != 1 || z2.releases != 1 || len(z2.results) != 0 {
		t.Fatalf("started under the floor: calls %v releases %d results %v", z2.calls, z2.releases, z2.results)
	}
	if z2.jobs[0].attempts != 0 || z2.jobs[0].status != "queued" || z2.jobs[1].attempts != 0 {
		t.Fatalf("jobs %+v %+v", *z2.jobs[0], *z2.jobs[1])
	}
	if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Outcome != "released" || s.Score.Jobs[0].Code != "budget_floor" || s.Score.Failed != 0 {
		t.Fatalf("summary %+v", s.Score)
	}
}

// should-fix 1 (R5): the budget ends while score_publish is in flight (its
// reply never arrives). The site may have committed the publish, so the
// lease is never released: the job is acted on (and started) from the moment
// the call is sent, and settles failed budget_exhausted.
func TestScoreBudgetEndsDuringPublishNoRelease(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false))
	z := withScore(f, 1)
	z.publishEnabled, z.releaseSupported, z.hangAt = true, true, "publish"
	c := shortRunConfig(t, f)
	c.ScoreMode = ScorePublish
	s, e := Run(context.Background(), c, io.Discard)
	if e != ErrBudget {
		t.Fatalf("run error %v", e)
	}
	if z.calls["publish"] != 1 || z.calls["release"] != 0 || f.puts != 0 || s.Score.Released != 0 {
		t.Fatalf("released a lease after sending score_publish: calls %v puts %d %+v", z.calls, f.puts, s.Score)
	}
	if len(z.results) != 1 || z.results[0]["error"] != "budget_exhausted" || z.jobs[0].attempts != 1 || z.jobs[0].status != "queued" {
		t.Fatalf("results %v job %+v", z.results, *z.jobs[0])
	}
}
