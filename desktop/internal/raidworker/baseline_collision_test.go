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

// Review r4, blocker 3. The 409 path keeps the entry because the matching
// original is a baseline (a collision, not our publication) and records that
// in the journal entry ("conflictReason": "baseline_match"). On the next runs
// reconciliation's finish answers complete for the hash, but that is the
// baseline's row: it is no proof for this intent. No run counts it merged,
// the night's failure and its backoff stay, the entry is rebuilt like
// parts_pending under backoff, and it turns overdue on the third
// reconciliation run.
func TestBaselineCollisionCompleteIsNotMerged(t *testing.T) {
	x, c := baselineCollisionSite(t)
	f := x.f
	hash := x.original.RawHash
	type want struct {
		conflicts, finishRequests, attempts, runs int
		overdue                                   bool
	}
	var lastRetry time.Time
	// Runs 1 and 2 build the pack (the saved rules); runs 3 and 4 only ask
	// finish, as the night cools down.
	for run, w := range []want{
		{conflicts: 1, finishRequests: 0, attempts: 1, runs: 0}, // the collision itself
		{conflicts: 2, finishRequests: 1, attempts: 2, runs: 1}, // first reconciliation: one rebuild
		{conflicts: 2, finishRequests: 2, attempts: 2, runs: 2}, // cooling down: no rebuild
		{conflicts: 2, finishRequests: 3, attempts: 2, runs: 3, overdue: true},
	} {
		s, err := Run(context.Background(), c, io.Discard)
		st, stateErr := openState(c.StateDir)
		if stateErr != nil {
			t.Fatal(stateErr)
		}
		n := x.counts()
		if built := run < 2; built && (s.ScoreConfig == nil || s.ScoreConfig.Rules != "hosted:7") {
			t.Fatalf("run %d fixture: the saved rules must build the pack: %+v", run+1, s.ScoreConfig)
		}
		if s.Merged != 0 || len(s.Retired) != 0 || err == nil {
			t.Fatalf("run %d settled the collision: %+v err=%v", run+1, s, err)
		}
		if n.conflicts != w.conflicts || n.finishRequests != w.finishRequests || n.starts != 0 || n.puts != 0 || n.finishes != 0 {
			t.Fatalf("run %d: conflicts=%d finish=%d starts=%d puts=%d, want conflicts=%d finish=%d and nothing published", run+1, n.conflicts, n.finishRequests, n.starts, n.puts, w.conflicts, w.finishRequests)
		}
		entry, ok := st.pending[hash]
		if !ok || entry.NightID != f.night || entry.Runs != w.runs {
			t.Fatalf("run %d: the entry must stay pending at age %d: %+v", run+1, w.runs, st.pending)
		}
		if reason := string(journalEntry(t, c, hash)["conflictReason"]); reason != `"baseline_match"` {
			t.Fatalf("run %d: pending.json does not record the collision: conflictReason=%s", run+1, reason)
		}
		failure, failed := st.failures[f.night]
		if !failed || failure.Reason != errUploadConflict.Error() || failure.Attempts != w.attempts || !failure.coolingDown(time.Now()) {
			t.Fatalf("run %d: the night's backoff was not kept: %+v (want %d attempts, cooling down)", run+1, failure, w.attempts)
		}
		if run == 2 && !failure.NextRetry.Equal(lastRetry) {
			t.Fatalf("run 3 moved the retry deadline while cooling down: %v -> %v", lastRetry, failure.NextRetry)
		}
		lastRetry = failure.NextRetry
		if !failedWith(s, f.night, errUploadConflict) {
			t.Fatalf("run %d does not report the conflict: %+v", run+1, s.Failures)
		}
		if len(s.Pending) != 1 || s.Pending[0].RawHash != hash || s.Pending[0].Runs != w.runs || s.Pending[0].Overdue != w.overdue {
			t.Fatalf("run %d: pending report %+v, want age %d overdue=%v", run+1, s.Pending, w.runs, w.overdue)
		}
	}
}

// The same rule from a journal on disk: an entry this build saved with
// "conflictReason": "baseline_match", its night cooling down after the
// collision. finish answers complete for the hash: not merged, the failure
// (reason, attempts, deadline) is unchanged, nothing is rebuilt while it
// cools down, and the entry stays pending with its flag.
func TestFlaggedCollisionEntryCompleteIsNotProof(t *testing.T) {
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
	s, err := Run(context.Background(), c, io.Discard)
	if st, err2 := openState(c.StateDir); err2 != nil {
		t.Fatal(err2)
	} else if s.Merged != 0 || err == nil || len(st.pending) != 1 || st.pending[hash].Runs != 2 {
		t.Fatalf("a complete for the collided hash settled the flagged entry: %+v err=%v pending=%v", s, err, st.pending)
	} else if got := st.failures[f.night]; got.Reason != cooling.Reason || got.Attempts != cooling.Attempts || !got.NextRetry.Equal(cooling.NextRetry) {
		t.Fatalf("the flagged entry's complete changed the backoff: %+v, want %+v", got, cooling)
	}
	if reason := string(journalEntry(t, c, hash)["conflictReason"]); reason != `"baseline_match"` {
		t.Fatalf("the flag was dropped: conflictReason=%s", reason)
	}
	if n := x.counts(); n.finishRequests != 1 || n.conflicts != 0 || n.starts != 0 || n.puts != 0 {
		t.Fatalf("a cooling flagged entry was rebuilt or published: %+v", n)
	}
	if !failedWith(s, f.night, errUploadConflict) {
		t.Fatalf("the cooling night is not reported: %+v", s.Failures)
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
