package raidworker

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// An unacked entry (run 1's start reply was lost) whose row is complete on
// the site, then officers save new rules: the resume's identity differs, but
// finish answered complete, so there is no pending row of ours to release.
// The worker does not ask restart: start re-establishes the identity (here a
// re-score) and settles in that run.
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
	if restarts != 0 || starts != 2 {
		t.Fatalf("run 2 restarts %d starts %d; want no restart, then a start", restarts, starts)
	}
	if got := pendingOnDisk(t, c); got != "{}" && got != "" {
		t.Fatalf("pending after run 2 = %s; want drained", got)
	}
}

// A resume whose finish answered parts_pending (a pending row of ours) under
// a changed identity asks restart. When the site refuses it with exactly 409
// upload_conflict (restart refuses a complete row, 0040:45; here the row's
// state changed between finish and restart), nothing was restarted: the
// worker goes on to start and classifies its reply as on a first try,
// instead of stopping at the restart. The start meets the old reservation's
// 409 here, so the entry stays pending under backoff, never retired as stale
// and never counted restarted.
func TestRestartConflictFallsThroughToStart(t *testing.T) {
	sc := fixtureConfig(t)
	f, c := identitySite(t, sc)
	f.failAt = "start" // run 1: the start reaches the site, its reply is lost
	if _, e := Run(context.Background(), c, io.Discard); e == nil {
		t.Fatal("run 1 did not stop at start")
	}
	entries := readJournal(t, c)
	if len(entries) != 1 || f.packJSON == nil {
		t.Fatalf("run 1 journal %v", entries)
	}
	var hash string
	for h := range entries {
		hash = h
	}
	f.reservedPack = append([]byte{}, f.packJSON...)
	sc.rules = rulesAt(t, 8)
	gate := newRestartGate(t, http.HandlerFunc(f.serve), http.StatusConflict, `{"error":"upload_conflict"}`)
	c.SiteURL = gate.srv.URL
	if e := os.Remove(filepath.Join(c.StateDir, "failures.json")); e != nil && !os.IsNotExist(e) {
		t.Fatal(e)
	}
	before := f.startCalls
	s, e := Run(context.Background(), c, io.Discard)
	if e == ErrAuth || e == ErrLocal || gate.count() != 1 || f.startCalls != before+1 {
		t.Fatalf("run 2: %v restarts=%d starts %d -> %d; want the refused restart, then one start", e, gate.count(), before, f.startCalls)
	}
	if s.Restarted != 0 || s.Merged != 0 || len(s.Retired) != 0 || !failedWith(s, f.night, errUploadConflict) {
		t.Fatalf("run 2 = %+v; want the start's upload_conflict, nothing restarted or retired", s)
	}
	if _, ok := readJournal(t, c)[hash]; !ok {
		t.Fatal("the entry was dropped")
	}
}
