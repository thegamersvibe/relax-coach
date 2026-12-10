package raidworker

import (
	"context"
	"io"
	"testing"
)

// An unacked entry (run 1's start reply was lost) whose row is complete on
// the site, then officers save new rules: the resume's identity differs, so
// the worker asks restart, and the site refuses it for a complete row
// (upload_conflict, 0040:45). There is no pending row to release: the worker
// must go on to start, whose reply re-establishes the identity (here a
// re-score), and settle in that run instead of restarting forever.
func TestUnackedStaleIdentityCompleteRowSettles(t *testing.T) {
	x, c := newRowSite(t, true)
	hash := x.f.expected

	s, err := Run(context.Background(), c, io.Discard)
	if err == nil || s.Merged != 0 {
		t.Fatalf("run 1 = merged %d, err %v; want the lost start", s.Merged, err)
	}
	requireUnacked(t, "run 1", c, hash)

	x.f.scoreConfig.rules = &siteDoc{int64(8), fixtureBytes(t, "rules-body.json")}
	expireBackoff(t, c, x.f.night)
	s, err = Run(context.Background(), c, io.Discard)
	x.mu.Lock()
	restarts, starts := x.restarts, len(x.starts)
	x.mu.Unlock()
	if err != nil || s.Merged != 1 || len(s.Retired) != 0 || s.Restarted != 0 {
		t.Fatalf("run 2 = merged %d retired %v restarted %d err %v; want one merge, no restart counted", s.Merged, s.Retired, s.Restarted, err)
	}
	if restarts != 1 || starts != 2 {
		t.Fatalf("run 2 restarts %d starts %d; want the refused restart, then a start", restarts, starts)
	}
	if got := pendingOnDisk(t, c); got != "{}" && got != "" {
		t.Fatalf("pending after run 2 = %s; want drained", got)
	}
}
