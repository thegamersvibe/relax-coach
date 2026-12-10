package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// workerVersionKept is the retirement reason of PR #144 review r5's ruling:
// this worker token's own earlier publication of the same night bytes stays.
// Tests name it by its text so the reason stays fixed.
const workerVersionKept = "worker_version_kept"

// ownOldBinarySite is an exactConflictSite whose matching original is this
// worker token's own earlier merged output (role baseline), written by an
// older worker binary: the same raw bytes (rawHash, rawBytes) under another
// manifest (its parts encoded by another producer). The site's start answers
// 409 for a different manifest on that row (0036:282-283), and finish answers
// complete for the hash, which the site does only for this token's own row
// (0036:450 forbids any other).
func ownOldBinarySite(t *testing.T, finish func(w http.ResponseWriter, hash string) bool) (*exactConflictSite, Config) {
	t.Helper()
	if finish == nil {
		finish = func(w http.ResponseWriter, hash string) bool {
			_, _ = io.WriteString(w, `{"rawHash":"`+hash+`","status":"complete"}`)
			return true
		}
	}
	x := newExactConflictSite(t, finish)
	f := x.f
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = []string{sum([]byte("old root one")), sum([]byte("old root two"))}
	c := mergeConfig(t, f)
	c.SiteURL = x.srv.URL
	return x, c
}

// PR #144 review r5 (ruling): an own upload by an OLD binary. The rebuilt
// night has the same raw bytes as the baseline this token published before,
// under another manifest, so every start answers 409 and finish answers
// complete. The entry retires as worker_version_kept in ONE run: reported in
// retired, pending.json empty, never counted merged, nothing deferred, exit 0.
// The night is held for a day like app_version_kept: waiting keeps offering
// it (a 409 changes nothing its query reads), and a run inside the hold
// skips it quietly; after the hold one rebuild checks it again with the same
// outcome; once waiting stops offering it the hold is dropped.
func TestOwnOldBinaryBaselineRetiresAsWorkerVersionKept(t *testing.T) {
	x, c := ownOldBinarySite(t, nil)
	f := x.f
	hash := x.original.RawHash
	sources := append([]Source{}, f.sources...)
	unchanged := func(run string) {
		t.Helper()
		n := x.counts()
		if n.starts != 0 || n.puts != 0 || n.finishes != 0 || !reflect.DeepEqual(n.sources, sources) {
			t.Fatalf("%s changed the site: starts=%d puts=%d finishes=%d", run, n.starts, n.puts, n.finishes)
		}
	}
	settled := func(run string, s Summary, err error) {
		t.Helper()
		st, stateErr := openState(c.StateDir)
		if stateErr != nil {
			t.Fatal(stateErr)
		}
		if err != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 || len(s.Pending) != 0 {
			t.Fatalf("%s: the kept worker version is a settled outcome, not merged and not deferred: %+v err=%v", run, s, err)
		}
		if len(st.pending) != 0 || !retiredWith(s, hash, workerVersionKept) {
			t.Fatalf("%s did not retire the entry as %s: pending=%v retired=%+v", run, workerVersionKept, st.pending, s.Retired)
		}
		if b, e := os.ReadFile(filepath.Join(c.StateDir, "pending.json")); e != nil || string(b) != "{}" {
			t.Fatalf("%s: pending.json on disk is not empty: %s %v", run, b, e)
		}
		if got := st.failures[f.night]; got.Reason != workerVersionKept || got.NextRetry.Before(time.Now().Add(23*time.Hour)) || got.NextRetry.After(time.Now().Add(appVersionRecheck)) {
			t.Fatalf("%s: the night is not held one day as %s: %+v", run, workerVersionKept, got)
		}
		unchanged(run)
	}

	s, err := Run(context.Background(), c, io.Discard)
	// The fixture is the old binary's case: the worker proposed the same raw
	// bytes under a manifest other than the baseline's.
	proposed := x.proposedManifests()
	if len(proposed) != 1 || proposed[0].RawHash != hash || proposed[0].RawBytes != x.original.RawBytes || reflect.DeepEqual(proposed[0], x.original) {
		t.Fatalf("fixture: want one start with the baseline's raw bytes under another manifest: %+v (baseline %+v)", proposed, x.original)
	}
	if n := x.counts(); n.conflicts != 1 || n.finishRequests != 1 {
		t.Fatalf("run 1 fixture: one conflict, finish asked once: %+v", n)
	}
	settled("run 1", s, err)

	// Run 2: waiting still offers the night. No rebuild, no originals read,
	// no finish, nothing deferred, exit 0.
	before := x.counts()
	s, err = Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 || len(s.Retired) != 0 {
		t.Fatalf("run 2: the held night must be skipped quietly: %+v err=%v", s, err)
	}
	if n := x.counts(); n.conflicts != before.conflicts || n.readsAfterConflict != before.readsAfterConflict || n.finishRequests != before.finishRequests {
		t.Fatalf("run 2 rebuilt the held night: %+v, before %+v", n, before)
	}
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if st.failures[f.night].Reason != workerVersionKept || len(st.pending) != 0 {
		t.Fatalf("run 2 dropped the hold while waiting still offers the night: %+v pending=%v", st.failures, st.pending)
	}
	unchanged("run 2")

	// Run 3: the hold has passed: one rebuild, the same outcome, exit 0.
	hold := st.failures[f.night]
	hold.NextRetry = time.Now().UTC().Add(-time.Minute)
	st.failures[f.night] = hold
	if err = st.saveFailures(); err != nil {
		t.Fatal(err)
	}
	s, err = Run(context.Background(), c, io.Discard)
	if n := x.counts(); n.conflicts != 2 || n.finishRequests != 2 {
		t.Fatalf("run 3: want one more rebuild and finish: %+v", n)
	}
	settled("run 3", s, err)

	// Run 4: waiting no longer offers the night; the hold is dropped.
	f.mu.Lock()
	f.ready = false
	f.mu.Unlock()
	s, err = Run(context.Background(), c, io.Discard)
	if st, err2 := openState(c.StateDir); err2 != nil {
		t.Fatal(err2)
	} else if err != nil || x.counts().conflicts != 2 || len(st.failures) != 0 || len(st.pending) != 0 {
		t.Fatalf("run 4: the hold must be dropped once waiting stops offering the night: %+v err=%v failures=%v", s, err, st.failures)
	}
}

// A baseline match whose finish is not complete keeps d442d7d's handling:
// not_found or parts_pending (no finished row of this token for the hash) is
// a pending upload_conflict with the collision recorded. Never merged, never
// retired, never held as a kept version.
func TestBaselineMatchUnfinishedRowStaysPending(t *testing.T) {
	for name, reply := range map[string]struct {
		status int
		body   string
	}{
		"not_found":     {404, `{"error":"not_found"}`},
		"parts_pending": {409, `{"error":"parts_pending"}`},
	} {
		t.Run(name, func(t *testing.T) {
			x, c := ownOldBinarySite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(reply.status)
				_, _ = io.WriteString(w, reply.body)
				return true
			})
			s, err := Run(context.Background(), c, io.Discard)
			st, stateErr := openState(c.StateDir)
			if stateErr != nil {
				t.Fatal(stateErr)
			}
			if err == nil || s.Merged != 0 || len(s.Retired) != 0 || len(st.pending) != 1 || x.counts().finishRequests != 1 {
				t.Fatalf("an unfinished row settled the baseline match: %+v err=%v pending=%v finish=%d", s, err, st.pending, x.counts().finishRequests)
			}
			if !failedWith(s, x.f.night, errUploadConflict) || st.failures[x.f.night].Reason != errUploadConflict.Error() {
				t.Fatalf("want %v, got failures=%+v marker=%+v", errUploadConflict, s.Failures, st.failures[x.f.night])
			}
			if reason := string(journalEntry(t, c, x.original.RawHash)["conflictReason"]); reason != `"baseline_match"` {
				t.Fatalf("pending.json does not record the collision: conflictReason=%s", reason)
			}
		})
	}
}

// The collision is recorded before finish is asked, so a finish reply that
// decides nothing (here a contradictory one, site_protocol_invalid) leaves a
// flagged entry: the next run's complete for the hash then retires it as
// worker_version_kept and never counts it merged. The fake's finish handler
// reads pending.json itself when finish arrives (review r6, minor 3): the
// entry must already carry conflictReason then, not only after Run returns.
func TestBaselineMatchFlagRecordedBeforeFinish(t *testing.T) {
	var mu sync.Mutex
	reply := `{"rawHash":"HASH","status":"complete","error":"parts_pending"}`
	stateDir := ""
	var unrecorded []string // pending.json as finish found it, when unflagged
	x, c := ownOldBinarySite(t, func(w http.ResponseWriter, hash string) bool {
		mu.Lock()
		body, dir := reply, stateDir
		mu.Unlock()
		b, err := os.ReadFile(filepath.Join(dir, "pending.json"))
		var journal map[string]map[string]json.RawMessage
		if err != nil || json.Unmarshal(b, &journal) != nil || string(journal[hash]["conflictReason"]) != `"baseline_match"` {
			mu.Lock()
			unrecorded = append(unrecorded, string(b))
			mu.Unlock()
		}
		_, _ = io.WriteString(w, strings.ReplaceAll(body, "HASH", hash))
		return true
	})
	mu.Lock()
	stateDir = c.StateDir
	mu.Unlock()
	finishedBeforeRecorded := func(run string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(unrecorded) != 0 {
			t.Fatalf("%s: finish was asked before pending.json recorded the collision: %q", run, unrecorded)
		}
	}
	hash := x.original.RawHash
	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if err == nil || s.Merged != 0 || len(s.Retired) != 0 || len(st.pending) != 1 || !failedWith(s, x.f.night, ErrProtocol) {
		t.Fatalf("run 1: a contradictory finish reply must keep the entry as %v: %+v err=%v pending=%v", ErrProtocol, s, err, st.pending)
	}
	if reason := string(journalEntry(t, c, hash)["conflictReason"]); reason != `"baseline_match"` {
		t.Fatalf("run 1: pending.json does not record the collision: conflictReason=%s", reason)
	}
	if x.counts().finishRequests != 1 {
		t.Fatalf("run 1 fixture: finish asked once: %+v", x.counts())
	}
	finishedBeforeRecorded("run 1")
	mu.Lock()
	reply = `{"rawHash":"HASH","status":"complete"}`
	mu.Unlock()
	s, err = Run(context.Background(), c, io.Discard)
	if st, stateErr = openState(c.StateDir); stateErr != nil {
		t.Fatal(stateErr)
	}
	if s.Merged != 0 || len(st.pending) != 0 || !retiredWith(s, hash, workerVersionKept) || st.failures[x.f.night].Reason != workerVersionKept {
		t.Fatalf("run 2: the flagged entry's complete must retire it as %s: %+v err=%v pending=%v failures=%v", workerVersionKept, s, err, st.pending, st.failures)
	}
	finishedBeforeRecorded("run 2")
}

// PR #144 review r6, minor 2: only "baseline_match" authorizes
// worker_version_kept. A conflictReason this build does not know (a later
// build's) with finish complete is neither retired nor merged: the entry stays
// in pending.json with its reason, and the night is reported as an
// upload_conflict failure, run after run, without a rebuild.
func TestUnknownConflictReasonStaysPending(t *testing.T) {
	x, c := baselineCollisionSite(t)
	f := x.f
	hash := x.original.RawHash
	journal := `{"` + hash + `":{"nightId":"` + f.night + `","runs":1,"conflictReason":"future_unresolved"}}`
	if err := os.MkdirAll(c.StateDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.StateDir, "pending.json"), []byte(journal), 0600); err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		s, err := Run(context.Background(), c, io.Discard)
		st, stateErr := openState(c.StateDir)
		if stateErr != nil {
			t.Fatal(stateErr)
		}
		if err == nil || s.Merged != 0 || len(s.Retired) != 0 || len(st.pending) != 1 || !failedWith(s, f.night, errUploadConflict) {
			t.Fatalf("run %d: an unknown conflictReason must keep the entry pending as a failure: %+v err=%v pending=%v", run, s, err, st.pending)
		}
		if reason := string(journalEntry(t, c, hash)["conflictReason"]); reason != `"future_unresolved"` {
			t.Fatalf("run %d: pending.json lost the entry's reason: %s", run, pendingOnDisk(t, c))
		}
		if got := st.failures[f.night]; got.Reason != errUploadConflict.Error() {
			t.Fatalf("run %d: the night must fail as %v, not be held: %+v", run, errUploadConflict, got)
		}
		if n := x.counts(); n.finishRequests != run || n.conflicts != 0 || n.starts != 0 || n.puts != 0 {
			t.Fatalf("run %d: one finish per run, no rebuild, nothing published: %+v", run, n)
		}
	}
}

// failures.json written by this build reads back: worker_version_kept is a
// known reason. An unknown reason is still refused.
func TestWorkerVersionKeptReasonIsRead(t *testing.T) {
	const night = "0000000000000000000000000000000000000000000000000000000000000def"
	for reason, ok := range map[string]bool{workerVersionKept: true, "worker_version_kept_later": false} {
		dir := filepath.Join(t.TempDir(), "state")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		body := `{"` + night + `":{"nightId":"` + night + `","reason":"` + reason + `","attempts":1,"nextRetry":"2026-01-01T00:00:00Z"}}`
		if err := os.WriteFile(filepath.Join(dir, "failures.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := openState(dir); (err == nil) != ok {
			t.Fatalf("reason %q: openState err=%v, want accepted=%v", reason, err, ok)
		}
	}
}
