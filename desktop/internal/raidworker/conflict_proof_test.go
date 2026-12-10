package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// exactConflictSite is TestExistingExactBytesConflictIsNoop's exact-hash
// fixture: source 0 already holds the night's exact output bytes under other
// gzip descriptors, and every start answers 409 upload_conflict. finish, when
// set, answers the site's finish replies; it returns false to leave a request
// to the fake site. Its counters are written on handler goroutines under the
// fake site's lock; tests read them, and the fake's, through counts.
type exactConflictSite struct {
	f                  *fakeSite
	srv                *httptest.Server
	original           Manifest
	conflicts          int
	finishRequests     int
	readsAfterConflict int
	// proposed holds the manifest of every start, in order.
	proposed []Manifest
}

func newExactConflictSite(t *testing.T, finish func(w http.ResponseWriter, hash string) bool) *exactConflictSite {
	t.Helper()
	raw := syntheticNightSegment(t, withNextSession(t, syntheticLog(t, true, false)))
	f := newFakeSite(t, raw, syntheticLog(t, false, false))
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	z.Comment = "independent synthetic producer"
	if _, err := z.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.blobs["/source/0"] = compressed.Bytes()
	object := Object{SHA256: sum(compressed.Bytes()), Bytes: int64(compressed.Len())}
	f.sources[0].Manifest.Parts[0].Object, f.sources[0].Parts[0].Object = object, object
	x := &exactConflictSite{f: f, original: f.sources[0].Manifest}
	x.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action   string          `json:"action"`
			RawHash  string          `json:"rawHash"`
			Manifest json.RawMessage `json:"manifest"`
		}
		_ = json.Unmarshal(b, &control)
		if r.URL.Path == workerBase+"upload" {
			switch control.Action {
			case "start":
				var proposed Manifest
				_ = json.Unmarshal(control.Manifest, &proposed)
				f.mu.Lock()
				x.conflicts++
				x.proposed = append(x.proposed, proposed)
				f.mu.Unlock()
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
				return
			case "finish":
				f.mu.Lock()
				x.finishRequests++
				f.mu.Unlock()
				if finish != nil && finish(w, control.RawHash) {
					return
				}
			}
		}
		f.mu.Lock()
		if r.URL.Path == workerBase+"originals" && x.conflicts > 0 {
			x.readsAfterConflict++
		}
		f.mu.Unlock()
		f.serve(w, r)
	}))
	t.Cleanup(x.srv.Close)
	return x
}

// conflictCounts is a snapshot of exactConflictSite's counters and the fake
// site's, taken under the fake's lock.
type conflictCounts struct {
	conflicts, finishRequests, readsAfterConflict int
	starts, puts, finishes                        int
	sources                                       []Source
}

func (x *exactConflictSite) counts() conflictCounts {
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	return conflictCounts{x.conflicts, x.finishRequests, x.readsAfterConflict, x.f.starts, x.f.puts, x.f.finishes, append([]Source{}, x.f.sources...)}
}

// proposedManifests is a copy of the manifests the worker proposed at start,
// read under the fake's lock.
func (x *exactConflictSite) proposedManifests() []Manifest {
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	return append([]Manifest{}, x.proposed...)
}

func failedWith(s Summary, night string, reason error) bool {
	for _, failure := range s.Failures {
		if failure.NightID == night && failure.Reason == reason.Error() {
			return true
		}
	}
	return false
}

// appVersionKept is the retirement reason of the app-night case (PR #144
// round 3, SF2). Tests name it by its text so the reason stays fixed.
const appVersionKept = "app_version_kept"

func retiredWith(s Summary, hash, reason string) bool {
	return len(s.Retired) == 1 && s.Retired[0].RawHash == hash && s.Retired[0].Reason == reason
}

// PR #144 round 3 (SF2), the reviewer's scenario: the officers saved rules
// (hosted revision 7), so the worker's pipeline pack differs from the pack of
// the complete verified original that holds the same raw bytes (an app
// upload). start answers 409 and finish not_found: the site holds no worker
// row for the hash. The app's version of the night stays: the journal entry
// retires in that same run as app_version_kept (reported in retired, never
// counted merged), pending.json is empty afterwards and the run exits 0.
// The site keeps offering the night in waiting (0036's waiting query does not
// change on a 409), so a later run must skip it without a rebuild and still
// exit 0; after the one-day re-check window it is rebuilt once more; once
// waiting stops offering it the marker is dropped.
func TestExactBytesConflictUnderSavedRulesKeepsAppVersion(t *testing.T) {
	x := newExactConflictSite(t, nil) // finish: the fake site's 404 not_found
	f := x.f
	f.scoreConfig = fixtureConfig(t)
	c := pipelineMergeConfig(t, f)
	c.SiteURL = x.srv.URL
	hash := x.original.RawHash
	sources := append([]Source{}, f.sources...)
	unchanged := func(run string) {
		t.Helper()
		n := x.counts()
		if n.starts != 0 || n.puts != 0 || n.finishes != 0 || !reflect.DeepEqual(n.sources, sources) {
			t.Fatalf("%s changed the site: starts=%d puts=%d finishes=%d", run, n.starts, n.puts, n.finishes)
		}
	}

	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if s.ScoreConfig == nil || s.ScoreConfig.Rules != "hosted:7" || x.counts().conflicts != 1 || x.counts().finishRequests != 1 {
		t.Fatalf("run 1 fixture: the saved rules must build the pack and meet the conflict once: note=%+v conflicts=%d finish=%d err=%v", s.ScoreConfig, x.counts().conflicts, x.counts().finishRequests, err)
	}
	if err != nil || s.Merged != 0 || s.Deferred != 0 {
		t.Fatalf("run 1: the kept app version is a settled outcome, not merged and not deferred: %+v err=%v", s, err)
	}
	if len(st.pending) != 0 || len(s.Pending) != 0 || !retiredWith(s, hash, appVersionKept) {
		t.Fatalf("run 1 did not retire the entry as %s: pending=%v retired=%+v", appVersionKept, st.pending, s.Retired)
	}
	if failedWith(s, f.night, errUploadConflict) || st.failures[f.night].Reason != appVersionKept {
		t.Fatalf("run 1: the night must be marked %s, not failed: failures=%+v marker=%+v", appVersionKept, s.Failures, st.failures[f.night])
	}
	unchanged("run 1")

	// Run 2: waiting still offers the night. No rebuild, no originals read,
	// no finish, nothing deferred, exit 0.
	reads, finishes := x.counts().readsAfterConflict, x.counts().finishRequests
	s, err = Run(context.Background(), c, io.Discard)
	if st, stateErr = openState(c.StateDir); stateErr != nil {
		t.Fatal(stateErr)
	}
	if err != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 || len(s.Retired) != 0 {
		t.Fatalf("run 2: the kept night must be skipped quietly: %+v err=%v", s, err)
	}
	if x.counts().conflicts != 1 || x.counts().readsAfterConflict != reads || x.counts().finishRequests != finishes || len(st.pending) != 0 {
		t.Fatalf("run 2 rebuilt the kept night: conflicts=%d reads=%d finish=%d pending=%v", x.counts().conflicts, x.counts().readsAfterConflict, x.counts().finishRequests, st.pending)
	}
	if st.failures[f.night].Reason != appVersionKept {
		t.Fatalf("run 2 dropped the marker while waiting still offers the night: %+v", st.failures)
	}
	unchanged("run 2")

	// Run 3: the re-check window has passed (new uploads could change the
	// composition): one rebuild, the same outcome, still exit 0.
	marker := st.failures[f.night]
	if marker.NextRetry.Before(time.Now().Add(23 * time.Hour)) {
		t.Fatalf("the marker's re-check window is shorter than a day: %v", marker.NextRetry)
	}
	marker.NextRetry = time.Now().UTC().Add(-time.Minute)
	st.failures[f.night] = marker
	if e := st.saveFailures(); e != nil {
		t.Fatal(e)
	}
	s, err = Run(context.Background(), c, io.Discard)
	if st, stateErr = openState(c.StateDir); stateErr != nil {
		t.Fatal(stateErr)
	}
	if err != nil || s.Merged != 0 || x.counts().conflicts != 2 || len(st.pending) != 0 || !retiredWith(s, hash, appVersionKept) || st.failures[f.night].Reason != appVersionKept {
		t.Fatalf("run 3: the re-check must keep the app version again: %+v err=%v conflicts=%d pending=%v", s, err, x.counts().conflicts, st.pending)
	}
	unchanged("run 3")

	// Run 3b (review r3, point 3): a marker saved with a 2099 deadline (no
	// build writes one) counts as due: one rebuild, the same outcome, and
	// the night is re-marked one day ahead.
	marker = st.failures[f.night]
	marker.NextRetry = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	st.failures[f.night] = marker
	if e := st.saveFailures(); e != nil {
		t.Fatal(e)
	}
	s, err = Run(context.Background(), c, io.Discard)
	if st, stateErr = openState(c.StateDir); stateErr != nil {
		t.Fatal(stateErr)
	}
	if err != nil || s.Merged != 0 || x.counts().conflicts != 3 || len(st.pending) != 0 || !retiredWith(s, hash, appVersionKept) {
		t.Fatalf("run 3b: a 2099 mark must be due: %+v err=%v conflicts=%d pending=%v", s, err, x.counts().conflicts, st.pending)
	}
	if got := st.failures[f.night]; got.Reason != appVersionKept || got.NextRetry.After(time.Now().Add(appVersionRecheck)) || got.NextRetry.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("run 3b did not re-mark the night one day ahead: %+v", got)
	}
	unchanged("run 3b")

	// Run 4: waiting no longer offers the night; the marker is dropped.
	f.mu.Lock()
	f.ready = false
	f.mu.Unlock()
	s, err = Run(context.Background(), c, io.Discard)
	if st, stateErr = openState(c.StateDir); stateErr != nil {
		t.Fatal(stateErr)
	}
	if err != nil || x.counts().conflicts != 3 || len(st.failures) != 0 || len(st.pending) != 0 {
		t.Fatalf("run 4: the marker must be dropped once waiting stops offering the night: %+v err=%v failures=%v", s, err, st.failures)
	}
}

// A journal written by d1bee36 holds the entry with the conflict flag. Its
// not_found takes the rebuild path (no original can be checked there); the
// rebuild meets the same 409, the same verified original and not_found, and
// retires the entry as app_version_kept in that run, reported once.
func TestFlaggedConflictEntryRetiresAsAppVersionKept(t *testing.T) {
	x := newExactConflictSite(t, nil)
	f := x.f
	f.scoreConfig = fixtureConfig(t)
	c := pipelineMergeConfig(t, f)
	c.SiteURL = x.srv.URL
	hash := x.original.RawHash
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: f.night, Runs: 1, Conflict: true}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	// With the score-mode change (A3) an entry journaled before the identity
	// fields counts as built under another config: run 1 retires it as
	// publication_stale (this site has no restart) before any rebuild. The
	// night is still offered by waiting, so run 2 rebuilds it, meets the 409
	// and finish not_found, and settles it as app_version_kept.
	s, err := Run(context.Background(), c, io.Discard)
	if st, err2 := openState(c.StateDir); err2 != nil {
		t.Fatal(err2)
	} else if err != nil || s.Merged != 0 || len(st.pending) != 0 || !retiredWith(s, hash, errPublicationStale.Error()) || x.counts().conflicts != 0 {
		t.Fatalf("run 1: the pre-identity flagged entry must retire as publication_stale: %+v err=%v pending=%v conflicts=%d", s, err, st.pending, x.counts().conflicts)
	}
	s, err = Run(context.Background(), c, io.Discard)
	if st, err2 := openState(c.StateDir); err2 != nil {
		t.Fatal(err2)
	} else if err != nil || s.Merged != 0 || s.Deferred != 0 || len(st.pending) != 0 || !retiredWith(s, hash, appVersionKept) {
		t.Fatalf("run 2 did not settle the night as %s: %+v err=%v pending=%v", appVersionKept, s, err, st.pending)
	} else if st.failures[f.night].Reason != appVersionKept {
		t.Fatalf("run 2 left no marker: %+v", st.failures)
	}
	if n := x.counts(); n.conflicts != 1 || n.starts != 0 || n.puts != 0 {
		t.Fatalf("expected exactly one rebuild meeting the 409: conflicts=%d finish=%d", n.conflicts, n.finishRequests)
	}
}

// PR #144 review r3, point 2: only the app's own upload is the app's version.
// The site lists an app (non-worker) upload as role "input" and the worker's
// earlier merged output as "baseline". A verified baseline holding the exact
// output bytes, with finish answering not_found, is no app version to keep:
// the entry stays pending and the night fails with upload_conflict, as with
// parts_pending. Nothing is retired or marked app_version_kept. Since review
// r5 (worker_version_kept) finish is asked for a baseline match too: only its
// complete retires the entry; not_found keeps it, with the collision recorded.
func TestExactBytesConflictBaselineMatchStaysPending(t *testing.T) {
	x := newExactConflictSite(t, nil) // finish: the fake site's 404 not_found
	f := x.f
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = []string{sum([]byte("old root one")), sum([]byte("old root two"))}
	c := mergeConfig(t, f)
	c.SiteURL = x.srv.URL
	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if x.counts().conflicts != 1 || x.counts().finishRequests != 1 {
		t.Fatalf("a baseline match must meet the conflict and ask finish once: conflicts=%d finish=%d err=%v %+v", x.counts().conflicts, x.counts().finishRequests, err, s)
	}
	if reason := string(journalEntry(t, c, x.original.RawHash)["conflictReason"]); reason != `"baseline_match"` {
		t.Fatalf("pending.json does not record the collision: conflictReason=%s", reason)
	}
	if err == nil || s.Merged != 0 || len(s.Retired) != 0 || len(st.pending) != 1 {
		t.Fatalf("a baseline match settled the night: %+v err=%v pending=%v", s, err, st.pending)
	}
	if _, ok := st.pending[x.original.RawHash]; !ok {
		t.Fatalf("the entry for the matched hash is gone: %v", st.pending)
	}
	if !failedWith(s, f.night, errUploadConflict) || st.failures[f.night].Reason != errUploadConflict.Error() {
		t.Fatalf("want %v, got failures=%+v marker=%+v", errUploadConflict, s.Failures, st.failures[f.night])
	}
	if x.counts().starts != 0 || x.counts().puts != 0 || x.counts().finishes != 0 {
		t.Fatal("collision changed the site")
	}
}

// Control: after the 409, finish answers complete for this hash (the worker's
// own row finished), which is the one proof that settles the night.
func TestExactBytesConflictFinishCompleteSettles(t *testing.T) {
	x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
		_, _ = io.WriteString(w, `{"rawHash":"`+hash+`","status":"complete"}`)
		return true
	})
	c := mergeConfig(t, x.f)
	c.SiteURL = x.srv.URL
	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if err != nil || s.Merged != 1 || len(st.pending) != 0 || len(st.failures) != 0 || x.counts().finishRequests != 1 {
		t.Fatalf("finish complete did not settle the conflict: %+v err=%v finishRequests=%d", s, err, x.counts().finishRequests)
	}
	if x.counts().conflicts != 1 || x.counts().starts != 0 || x.counts().puts != 0 || !reflect.DeepEqual(x.original, x.counts().sources[0].Manifest) {
		t.Fatal("collision changed the existing representation")
	}
}

// PR #144 round 4 should-fix: after a worker-token rotation the matching
// complete original can be a baseline written by the OLD token. Its row is
// another worker's, so the site answers finish with 403 forbidden. Round 4
// never asked finish for a baseline match, so that 403 could not stop the
// run. Review r5 (worker_version_kept) asks it: finish's complete is the one
// proof that the baseline is this token's own earlier output. The 403
// "forbidden" is errFinishForbidden (3404d07) and still never stops the run:
// the night is a pending upload_conflict with the collision recorded. The
// next run's reconciliation meets the same 403 and retires the entry as
// publication_forbidden (the night comes back through waiting), so the
// rotation is bounded, never stuck.
func TestRotatedTokenBaselineMatchForbiddenStaysPending(t *testing.T) {
	x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"forbidden"}`)
		return true
	})
	f := x.f
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = []string{sum([]byte("old root one")), sum([]byte("old root two"))}
	c := mergeConfig(t, f)
	c.SiteURL = x.srv.URL
	hash := x.original.RawHash
	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if err == ErrAuth || x.counts().finishRequests != 1 {
		t.Fatalf("the rotated-token baseline stopped the run or finish was not asked once: err=%v finish=%d %+v", err, x.counts().finishRequests, s)
	}
	if !failedWith(s, f.night, errUploadConflict) || len(st.pending) != 1 || s.Merged != 0 || len(s.Retired) != 0 {
		t.Fatalf("want a pending upload_conflict, got %+v pending=%v", s, st.pending)
	}
	if reason := string(journalEntry(t, c, hash)["conflictReason"]); reason != `"baseline_match"` {
		t.Fatalf("pending.json does not record the collision: conflictReason=%s", reason)
	}
	if st.failures[f.night].Reason == workerVersionKept {
		t.Fatalf("another token's row was kept as this worker's version: %+v", st.failures[f.night])
	}
	// Run 2: reconciliation's finish meets the same 403: the entry retires as
	// publication_forbidden and the run goes on.
	s, err = Run(context.Background(), c, io.Discard)
	if st, stateErr = openState(c.StateDir); stateErr != nil {
		t.Fatal(stateErr)
	}
	if err == ErrAuth || len(st.pending) != 0 || s.Merged != 0 || !retiredWith(s, hash, errFinishForbidden.Error()) {
		t.Fatalf("run 2: want the entry retired as %v and the run going on: %+v err=%v pending=%v", errFinishForbidden, s, err, st.pending)
	}
}

// A 403 from finish itself never stops the run, whoever's row it is: on the
// 409 path (an input match whose finish is forbidden) the night stays a
// pending upload_conflict; on reconciliation (a journal entry whose row the
// site no longer lets this token finish) the entry retires as
// publication_forbidden and the run goes on.
func TestFinishForbiddenNeverStopsTheRun(t *testing.T) {
	forbid := func(w http.ResponseWriter, hash string) bool {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"forbidden"}`)
		return true
	}
	t.Run("conflict_path", func(t *testing.T) {
		x := newExactConflictSite(t, forbid)
		c := mergeConfig(t, x.f)
		c.SiteURL = x.srv.URL
		s, err := Run(context.Background(), c, io.Discard)
		st, stateErr := openState(c.StateDir)
		if stateErr != nil {
			t.Fatal(stateErr)
		}
		if err == ErrAuth || x.counts().finishRequests != 1 {
			t.Fatalf("finish 403 stopped the run: err=%v finish=%d", err, x.counts().finishRequests)
		}
		if !failedWith(s, x.f.night, errUploadConflict) || len(st.pending) != 1 || s.Merged != 0 || len(s.Retired) != 0 {
			t.Fatalf("want a pending upload_conflict, got %+v pending=%v", s, st.pending)
		}
	})
	t.Run("reconciliation", func(t *testing.T) {
		x := newExactConflictSite(t, forbid)
		f := x.f
		c := mergeConfig(t, f)
		c.SiteURL = x.srv.URL
		const other = "0000000000000000000000000000000000000000000000000000000000000abc"
		st, err := openState(c.StateDir)
		if err != nil {
			t.Fatal(err)
		}
		st.pending[other] = publication{NightID: "0000000000000000000000000000000000000000000000000000000000000def", Runs: 1}
		if err = st.save(); err != nil {
			t.Fatal(err)
		}
		s, err := Run(context.Background(), c, io.Discard)
		if err == ErrAuth {
			t.Fatalf("finish 403 on reconciliation stopped the run: %+v", s)
		}
		st, err = openState(c.StateDir)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := st.pending[other]; ok {
			t.Fatalf("the forbidden entry stayed pending: %v", st.pending)
		}
		found := false
		for _, r := range s.Retired {
			if r.RawHash == other && r.Reason == "publication_forbidden" {
				found = true
			}
		}
		if !found {
			t.Fatalf("want %s retired as publication_forbidden, got %+v", other, s.Retired)
		}
		if x.counts().conflicts != 1 {
			t.Fatalf("the run did not go on to the offered night: conflicts=%d", x.counts().conflicts)
		}
	})
}

// A 403 on finish is the publication's own refusal only when the site names
// it exactly "forbidden" (another worker token's row). Any other 403 there
// (wrong_scope, an empty or malformed body) is the route refusing this
// token's credentials: worker_auth_refused, which stops the run before any
// publication is started or retired. The run has already counted every
// pending age (Runs); the journal is otherwise unchanged.
func TestFinishCredentialForbiddenStopsTheRun(t *testing.T) {
	for name, body := range map[string]string{
		"wrong_scope": `{"error":"wrong_scope"}`,
		"empty":       ``,
		"not_json":    `forbidden`,
		"folded":      `{"error":"forbidden","Error":"wrong_scope"}`,
		"number":      `{"error":403}`,
	} {
		t.Run(name, func(t *testing.T) {
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, body)
				return true
			})
			c := mergeConfig(t, x.f)
			c.SiteURL = x.srv.URL
			const other = "0000000000000000000000000000000000000000000000000000000000000abc"
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			st.pending[other] = publication{NightID: "0000000000000000000000000000000000000000000000000000000000000def", Runs: 1}
			if err = st.save(); err != nil {
				t.Fatal(err)
			}
			// A cooling failure for the offered night, so failures.json has
			// contents to keep.
			st.failures[x.f.night] = NightFailure{NightID: x.f.night, Reason: errUploadConflict.Error(), Attempts: 2, NextRetry: time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
			if err = st.saveFailures(); err != nil {
				t.Fatal(err)
			}
			failuresBefore, err := os.ReadFile(filepath.Join(c.StateDir, "failures.json"))
			if err != nil {
				t.Fatal(err)
			}
			pendingBefore := map[string]publication{}
			for h, entry := range st.pending {
				entry.Runs++ // the run counts every pending age before its ping
				pendingBefore[h] = entry
			}
			s, err := Run(context.Background(), c, io.Discard)
			if err != ErrAuth {
				t.Fatalf("a credential 403 on finish must stop the run as %v, got %v %+v", ErrAuth, err, s)
			}
			st, err = openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := st.pending[other]; !ok || len(s.Retired) != 0 || s.Merged != 0 {
				t.Fatalf("a credential 403 touched the journal: pending=%v retired=%+v", st.pending, s.Retired)
			}
			// Apart from the age count, the journal is as it was: no entry
			// added, dropped or changed, and failures.json byte for byte.
			if !reflect.DeepEqual(st.pending, pendingBefore) {
				t.Fatalf("a credential 403 changed pending.json beyond the run count: %+v, want %+v", st.pending, pendingBefore)
			}
			if failuresAfter, err := os.ReadFile(filepath.Join(c.StateDir, "failures.json")); err != nil || !bytes.Equal(failuresAfter, failuresBefore) {
				t.Fatalf("a credential 403 changed failures.json: %s, want %s (%v)", failuresAfter, failuresBefore, err)
			}
		})
	}
}
