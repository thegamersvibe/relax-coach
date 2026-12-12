package raidworker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// buiden (#170, 1): the fake site checks sourceResults against the issued
// sources' roles and the night's source_hashes, as the live site does
// (CONTRACT.md, amended 0043): a merged input (a baseline) reported dropped,
// or a log the night already covers reported dropped, is 409
// sources_unverified with nothing stored. Each case publishes the contract's
// request fixture (real night, pack and scored) with only the lease, the
// issued sourceSnapshot and the sourceResults filled in, so the role check is
// the only reason to refuse.

// leaseScoreJob leases the fake's one score job through the worker's client.
func leaseScoreJob(t *testing.T, f *fakeSite) (*client, ScoreJob) {
	t.Helper()
	c := newClient(scoreConfig(t, f, ScorePublish), testToken)
	var jobs struct {
		Jobs []ScoreJob `json:"jobs"`
	}
	if err := c.scoreRequest(context.Background(), "jobs", map[string]any{"limit": 1}, &jobs, 1<<20); err != nil || len(jobs.Jobs) != 1 {
		t.Fatalf("lease: %v %+v", err, jobs)
	}
	return c, jobs.Jobs[0]
}

// issuedSnapshot is the sourceSnapshot the fake's score/source hands out for
// job j. A publish must echo it (CONTRACT.md: a different sourceSnapshot is
// 409 sources_changed), so the fixture's placeholder value is replaced.
func issuedSnapshot(t *testing.T, c *client, j ScoreJob) string {
	t.Helper()
	var src scoreSource
	if err := c.scoreRequest(context.Background(), "source", map[string]any{"jobId": j.JobID, "attempt": j.Attempt}, &src, 1<<20); err != nil || src.SourceSnapshot == "" {
		t.Fatalf("score/source: %v %q", err, src.SourceSnapshot)
	}
	return src.SourceSnapshot
}

// contractPublish is score-publish-request.json for job j with snapshot as
// its sourceSnapshot and results as its sourceResults.
func contractPublish(t *testing.T, j ScoreJob, snapshot string, results ...map[string]string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "score-publish", "score-publish-request.json"))
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatal(err)
	}
	for key, v := range map[string]any{"jobId": j.JobID, "attempt": j.Attempt, "sourceSnapshot": snapshot, "sourceResults": results} {
		if body[key], err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	return body
}

func reported(hash, status string) map[string]string {
	return map[string]string{"rawHash": hash, "status": status}
}

// publishRole sends refused, expects 409 sources_unverified with nothing
// recorded, then sends accepted (the same fixture, a different log dropped)
// and expects it stored: the request is valid apart from the dropped role.
func publishRole(t *testing.T, f *fakeSite, refused, accepted []map[string]string) {
	t.Helper()
	z := f.score
	c, j := leaseScoreJob(t, f)
	snapshot := issuedSnapshot(t, c, j)
	ctx := context.Background()
	if err := c.scoreRequest(ctx, "publish", contractPublish(t, j, snapshot, refused...), nil, 1<<20); err != errSourcesUnverified {
		t.Fatalf("publish %v answered %v, want 409 sources_unverified", refused, err)
	}
	if len(z.publishBodies) != 0 || len(z.publishes) != 0 {
		t.Fatalf("the fake recorded a refused publish: %d bodies", len(z.publishBodies))
	}
	if err := c.scoreRequest(ctx, "publish", contractPublish(t, j, snapshot, accepted...), nil, 1<<20); err != nil {
		t.Fatalf("control publish %v answered %v", accepted, err)
	}
	if len(z.publishBodies) != 1 {
		t.Fatalf("control publish not recorded: %d bodies", len(z.publishBodies))
	}
}

// buiden's repro: sources input and baseline, the baseline reported dropped.
func TestFakeSiteRefusesDroppedMergedInput(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
	f.sources[1].Role = "baseline"
	z := withScore(f, 1)
	z.publishEnabled = true
	input, baseline := f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash
	publishRole(t, f,
		[]map[string]string{reported(input, "verified"), reported(baseline, "dropped")},
		[]map[string]string{reported(input, "dropped"), reported(baseline, "verified")})
}

// Two input logs; the night already covers the second (its source_hashes),
// which is reported dropped.
func TestFakeSiteRefusesDroppedCoveredLog(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
	z := withScore(f, 1)
	z.publishEnabled = true
	h0, covered := f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash
	z.sourceHashes = []string{covered}
	publishRole(t, f,
		[]map[string]string{reported(h0, "verified"), reported(covered, "dropped")},
		[]map[string]string{reported(h0, "dropped"), reported(covered, "verified")})
}
