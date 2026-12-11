package raidworker

import (
	"context"
	"io"
	"testing"
	"time"
)

// مانع's A3 round 2 survivors.

// R3: the lease deadline is clamped to the site's leaseUntil plus
// scoreClockSkew. A site clock 10 minutes behind the worker's answers a
// 15-minute lease whose leaseUntil reads 5 minutes away on the worker's
// clock: the worker uses 5 + 2 = 7 minutes, not the 15 it counted itself
// (the site expires the lease on its own clock). A site clock ahead cannot
// lengthen the lease past the worker's own count.
func TestScoreLeaseDeadlineClampedToSiteLeaseUntil(t *testing.T) {
	for _, c := range []struct {
		skew time.Duration
		want time.Duration
	}{{-10 * time.Minute, 7 * time.Minute}, {10 * time.Minute, 15 * time.Minute}, {0, 15 * time.Minute}} {
		f, z := shadowSite(t, 1)
		z.siteSkew = c.skew
		cl := newClient(scoreConfig(t, f, ScoreShadow), testToken)
		at := time.Now()
		j, e := cl.leaseScoreJob(context.Background())
		if e != nil || j == nil {
			t.Fatalf("skew %v: %v", c.skew, e)
		}
		if got := j.deadline.Sub(at); got < c.want-5*time.Second || got > c.want+5*time.Second {
			t.Fatalf("skew %v: deadline in %v, want %v", c.skew, got, c.want)
		}
	}
}

// R6: the run budget ending before the job starts (here while the run's
// score_config is fetched, before any score/source call) releases the
// lease: no attempt is spent and nothing is settled.
func TestScoreBudgetBeforeStartReleases(t *testing.T) {
	f, z := shadowSite(t, 2)
	z.releaseSupported = true
	f.scoreConfig = &fakeScoreConfig{hang: true}
	c := shortRunConfig(t, f)
	s, e := Run(context.Background(), c, io.Discard)
	if e != ErrBudget {
		t.Fatalf("run error %v", e)
	}
	if z.calls["source"] != 0 || z.releases != 1 || len(z.results) != 0 || z.jobs[0].attempts != 0 || z.jobs[0].status != "queued" || z.jobs[1].attempts != 0 {
		t.Fatalf("calls %v releases %d results %v job %+v", z.calls, z.releases, z.results, *z.jobs[0])
	}
	if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Outcome != "released" || s.Score.Jobs[0].Code != "budget_exhausted" || s.Score.Released != 1 {
		t.Fatalf("summary %+v", s.Score)
	}
}
