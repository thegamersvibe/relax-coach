package raidworker

import (
	"context"
	"io"
	"testing"
)

// Contract amendments 10 and 11: score_release may be refused with 409
// job_started (the attempt already called score/source or score_publish) or
// 409 release_limit (the job was released three times). Either way the lease
// stands: the worker does nothing more with that job this run (no settle, no
// second release, no other call) and the score step ends as it would have.
func TestScoreRefusedReleaseLeavesLease(t *testing.T) {
	for _, code := range []string{"job_started", "release_limit"} {
		f, z := shadowSite(t, 2)
		z.releaseSupported, z.releaseRefusal = true, code
		f.scoreConfig = &fakeScoreConfig{hang: true} // budget ends before score/source
		s, e := Run(context.Background(), shortRunConfig(t, f), io.Discard)
		if e != ErrBudget {
			t.Fatalf("%s: run error %v", code, e)
		}
		if z.calls["release"] != 1 || z.calls["jobs"] != 1 || z.calls["source"] != 0 || z.calls["result"] != 0 || z.calls["night"] != 0 || len(z.results) != 0 {
			t.Fatalf("%s: further calls after a refused release: %v", code, z.calls)
		}
		if z.jobs[0].status != "running" || z.jobs[0].attempts != 1 || z.jobs[1].attempts != 0 {
			t.Fatalf("%s: the lease does not stand: %+v", code, *z.jobs[0])
		}
		if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Outcome != "left" || s.Score.Released != 0 {
			t.Fatalf("%s: summary %+v", code, s.Score)
		}
	}
}
