package raidworker

import (
	"context"
	"io"
	"testing"
)

// buiden (1): score/source issuing the same raw hash twice is a protocol
// error, as the merge job's reader refuses it (merge.go): the worker would
// otherwise report two sourceResults for one log. The job settles failed
// site_protocol_invalid and nothing is published.
func TestScoreSourceRejectsDuplicateRawHash(t *testing.T) {
	raw := syntheticLog(t, true, false)
	f := newFakeSite(t, raw, syntheticLog(t, true, true))
	dup := f.sources[0]
	f.sources[1] = dup
	z := withScore(f, 1)
	z.publishEnabled = true
	s, err := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if z.calls["publish"] != 0 || z.published != nil {
		t.Fatalf("a duplicate issued raw hash reached publish: calls %v", z.calls)
	}
	if len(z.results) != 1 || z.results[0]["outcome"] != "failed" || z.results[0]["error"] != "site_protocol_invalid" {
		t.Fatalf("duplicate raw hash not settled failed site_protocol_invalid: results %v calls %v", z.results, z.calls)
	}
	if s.Score == nil || s.Score.Failed != 1 {
		t.Fatalf("summary %+v", s.Score)
	}
}

// buiden (3): the fake site, like the live site with publishing on
// (CONTRACT.md, amended 0043), refuses a score/publish without sourceResults
// with 400 invalid_control, and one that does not cover exactly the issued
// set with at least one verified source with 409 sources_unverified. So
// every publish test in this package runs against the required field.
func TestFakeSiteRequiresSourceResults(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
	z := withScore(f, 1)
	z.publishEnabled = true
	c := newClient(scoreConfig(t, f, ScorePublish), testToken)
	ctx := context.Background()
	var jobs struct {
		Jobs []ScoreJob `json:"jobs"`
	}
	if err := c.scoreRequest(ctx, "jobs", map[string]any{"limit": 1}, &jobs, 1<<20); err != nil || len(jobs.Jobs) != 1 {
		t.Fatalf("lease: %v %+v", err, jobs)
	}
	j := jobs.Jobs[0]
	h0, h1 := f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash
	// The issued snapshot, so sourceResults is the only reason to refuse (#177).
	snapshot := issuedSnapshot(t, c, j)
	body := func(results any) map[string]any {
		b := map[string]any{"jobId": j.JobID, "attempt": j.Attempt, "sourceSnapshot": snapshot, "night": map[string]any{}, "pack": map[string]any{}, "scored": map[string]any{}}
		if results != nil {
			b["sourceResults"] = results
		}
		return b
	}
	src := func(h, s string) map[string]any { return map[string]any{"rawHash": h, "status": s} }
	for _, c2 := range []struct {
		name    string
		results any
		want    error
	}{
		{"missing", nil, ErrProtocol},
		{"empty", []any{}, ErrProtocol},
		{"unknown status", []any{src(h0, "verified"), src(h1, "maybe")}, ErrProtocol},
		{"unknown key", []any{map[string]any{"rawHash": h0, "status": "verified", "x": 1}, src(h1, "dropped")}, ErrProtocol},
		{"not the issued set", []any{src(h0, "verified")}, errSourcesUnverified},
		{"duplicate", []any{src(h0, "verified"), src(h0, "verified")}, errSourcesUnverified},
		{"none verified", []any{src(h0, "dropped"), src(h1, "dropped")}, errSourcesUnverified},
	} {
		before := len(z.publishBodies)
		if err := c.scoreRequest(ctx, "publish", body(c2.results), nil, 1<<20); err != c2.want {
			t.Fatalf("%s: publish answered %v, want %v", c2.name, err, c2.want)
		}
		if len(z.publishBodies) != before {
			t.Fatalf("%s: the fake accepted the publish", c2.name)
		}
	}
}
