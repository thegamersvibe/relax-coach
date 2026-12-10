package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// baselineCollisionSite is the reviewer's setup for PR #144 review r4,
// blocker 3: the real format-2 pack builder under saved rules (hosted
// revision 7), an unchanged waiting night, and a verified baseline that holds
// the night's exact output bytes. The baseline is this token's earlier merged
// output, so finish answers complete for its raw hash; every start answers
// 409 because the proposed pack revision differs from the baseline's.
func baselineCollisionSite(t *testing.T) (*exactConflictSite, Config) {
	t.Helper()
	x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
		_, _ = io.WriteString(w, `{"rawHash":"`+hash+`","status":"complete"}`)
		return true
	})
	f := x.f
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = []string{sum([]byte("old root one")), sum([]byte("old root two"))}
	f.scoreConfig = fixtureConfig(t)
	c := pipelineMergeConfig(t, f)
	c.SiteURL = x.srv.URL
	return x, c
}

// journalEntry reads one pending.json entry as raw JSON fields, so the test
// pins the on-disk encoding rather than the Go struct.
func journalEntry(t *testing.T, c Config, hash string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(c.StateDir, "pending.json"))
	if err != nil {
		t.Fatal(err)
	}
	var journal map[string]map[string]json.RawMessage
	if err := json.Unmarshal(b, &journal); err != nil {
		t.Fatal(err)
	}
	return journal[hash]
}

// Review r4, blocker 3, as ruled in review r5 (worker_version_kept). The
// reviewer's setup: the baseline holding the night's exact output bytes is
// this token's earlier merged output (finish answers complete for its hash:
// the site answers complete only for this token's own row), and every start
// answers 409. That complete is not this publication, so it is never counted
// merged; it proves this token's own earlier version of the same bytes
// stays. The entry retires in that same run as worker_version_kept: reported
// in retired, removed from pending.json, the night held for a day like
// app_version_kept, and the run exits 0. The journal never holds it, so it
// cannot turn overdue or hold the binary-switch drain.
func TestBaselineCollisionCompleteRetiresAsWorkerVersionKept(t *testing.T) {
	x, c := baselineCollisionSite(t)
	f := x.f
	hash := x.original.RawHash
	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if s.ScoreConfig == nil || s.ScoreConfig.Rules != "hosted:7" {
		t.Fatalf("fixture: the saved rules must build the pack: %+v", s.ScoreConfig)
	}
	if err != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 {
		t.Fatalf("the kept worker version is a settled outcome, not merged and not deferred: %+v err=%v", s, err)
	}
	if len(st.pending) != 0 || len(s.Pending) != 0 || !retiredWith(s, hash, workerVersionKept) {
		t.Fatalf("the collision did not retire as %s: pending=%v retired=%+v", workerVersionKept, st.pending, s.Retired)
	}
	if got := st.failures[f.night]; got.Reason != workerVersionKept || got.NextRetry.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("the night is not held for a day as %s: %+v", workerVersionKept, got)
	}
	if n := x.counts(); n.conflicts != 1 || n.finishRequests != 1 || n.starts != 0 || n.puts != 0 || n.finishes != 0 {
		t.Fatalf("want one conflict and one finish, nothing published: %+v", n)
	}
}

// The same rule from a journal on disk: an entry a d442d7d build saved with
// "conflictReason": "baseline_match" (that build kept it pending on every
// complete), its night cooling down after the collision. Reconciliation's
// finish answers complete for the hash: this token's own row, so the entry
// retires as worker_version_kept in that run without a rebuild: not merged,
// removed from pending.json, the night's upload_conflict failure replaced by
// the one-day hold. Waiting still offers the night; the hold skips it
// quietly, so the run exits 0.
func TestFlaggedCollisionEntryCompleteRetiresAsWorkerVersionKept(t *testing.T) {
	x, c := baselineCollisionSite(t)
	f := x.f
	hash := x.original.RawHash
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	cooling := NightFailure{NightID: f.night, Reason: errUploadConflict.Error(), Attempts: 1, NextRetry: time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
	st.failures[f.night] = cooling
	if err = st.saveFailures(); err != nil {
		t.Fatal(err)
	}
	journal := `{"` + hash + `":{"nightId":"` + f.night + `","runs":1,"conflictReason":"baseline_match"}}`
	if err = os.WriteFile(filepath.Join(c.StateDir, "pending.json"), []byte(journal), 0600); err != nil {
		t.Fatal(err)
	}
	s, runErr := Run(context.Background(), c, io.Discard)
	if st, err = openState(c.StateDir); err != nil {
		t.Fatal(err)
	}
	if runErr != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 || len(s.Pending) != 0 {
		t.Fatalf("the flagged entry's complete must settle it quietly (exit 0), never merged: %+v err=%v", s, runErr)
	}
	if len(st.pending) != 0 || !retiredWith(s, hash, workerVersionKept) {
		t.Fatalf("the flagged entry did not retire as %s: pending=%v retired=%+v", workerVersionKept, st.pending, s.Retired)
	}
	if b, err := os.ReadFile(filepath.Join(c.StateDir, "pending.json")); err != nil || string(b) != "{}" {
		t.Fatalf("pending.json on disk is not empty: %s %v", b, err)
	}
	if got := st.failures[f.night]; got.Reason != workerVersionKept || got.NextRetry.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("the night is not held for a day as %s: %+v", workerVersionKept, got)
	}
	if n := x.counts(); n.finishRequests != 1 || n.conflicts != 0 || n.starts != 0 || n.puts != 0 || n.finishes != 0 {
		t.Fatalf("the flagged entry was rebuilt or published: %+v", n)
	}
}

// Control: an ordinary lost start reply (no collision recorded) still settles
// on finish's complete, as before: merged, the entry deleted and the night's
// failure cleared. The same site, the same complete reply; waiting no longer
// offers the published night.
func TestLostStartEntryStillSettlesOnComplete(t *testing.T) {
	x, c := baselineCollisionSite(t)
	f := x.f
	f.ready = false
	hash := x.original.RawHash
	seedFailure(t, c, f.night, errUploadConflict, 1)
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: f.night, Runs: 1}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if st, err = openState(c.StateDir); err != nil {
		t.Fatal(err)
	}
	if s.Merged != 1 || len(st.pending) != 0 || len(st.failures) != 0 || x.counts().finishRequests != 1 || x.counts().conflicts != 0 {
		t.Fatalf("a plain lost-start entry did not settle on complete: %+v pending=%v failures=%v counts=%+v", s, st.pending, st.failures, x.counts())
	}
}

// Compatibility of the journal encoding. An entry without a collision is
// written exactly as main and the d1bee36/2aaac45 builds write it (no new
// key), and an entry written by those builds (main's {nightId, runs}, the
// earlier builds' "conflict": true) reads unchanged. An entry with the new
// key decodes with a decoder that does not know it (main's publication
// shape): encoding/json ignores the unknown key, so an older binary reads
// this build's journal.
func TestCollisionJournalEncodingCompatible(t *testing.T) {
	const night = "0000000000000000000000000000000000000000000000000000000000000def"
	b, err := json.Marshal(publication{NightID: night, Runs: 2})
	if err != nil || string(b) != `{"nightId":"`+night+`","runs":2}` {
		t.Fatalf("an unflagged entry changed its encoding: %s %v", b, err)
	}
	b, err = json.Marshal(publication{NightID: night, Runs: 2, ConflictReason: collisionBaselineMatch})
	if err != nil || string(b) != `{"nightId":"`+night+`","runs":2,"conflictReason":"baseline_match"}` {
		t.Fatalf("a collision entry's encoding: %s %v", b, err)
	}
	for name, body := range map[string]string{
		"main":     `{"nightId":"` + night + `","runs":2}`,
		"conflict": `{"nightId":"` + night + `","runs":2,"conflict":true}`,
		"new":      `{"nightId":"` + night + `","runs":2,"conflictReason":"baseline_match"}`,
	} {
		var p publication
		if err := json.Unmarshal([]byte(body), &p); err != nil || p.NightID != night || p.Runs != 2 || p.Conflict != (name == "conflict") || (p.ConflictReason == collisionBaselineMatch) != (name == "new") {
			t.Fatalf("%s journal entry: %+v %v", name, p, err)
		}
		// main's publication: nightId and runs only, read the same way.
		var old struct {
			NightID string `json:"nightId,omitempty"`
			Runs    int    `json:"runs"`
		}
		if err := json.Unmarshal([]byte(body), &old); err != nil || old.NightID != night || old.Runs != 2 {
			t.Fatalf("main's decoder cannot read the %s entry: %+v %v", name, old, err)
		}
	}
}
