package raidworker

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A start 409 asks finish for the hash (merge.go, input and baseline
// originals alike). With the site's server-scoring switch on, that finish can
// answer 409 server_scored too: the site's definitive refusal for the night.
// The entry retires as server_scored in that same run (never merged, never
// app_version_kept or worker_version_kept), the night is held, and the next
// run skips it quietly without a rebuild or another finish.
func TestServerScoredAfterStartConflictRetires(t *testing.T) {
	for _, role := range []string{appInputRole, "baseline"} {
		t.Run(role, func(t *testing.T) {
			body := serverScoredBody(t)
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write(body)
				return true
			})
			f := x.f
			f.sources[0].Role = role
			c := mergeConfig(t, f)
			c.SiteURL = x.srv.URL
			hash := x.original.RawHash
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 || len(s.Pending) != 0 || !retiredServerScored(s, hash) {
				t.Fatalf("run 1: %+v err=%v", s, err)
			}
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(st.pending) != 0 || st.failures[f.night].Reason != errServerScored.Error() {
				t.Fatalf("run 1: pending=%+v failures=%+v", st.pending, st.failures)
			}
			if n := x.counts(); n.conflicts != 1 || n.finishRequests != 1 || n.puts != 0 {
				t.Fatalf("run 1: %+v", n)
			}
			before := x.counts()
			s, err = Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 || len(s.Retired) != 0 || len(s.Pending) != 0 {
				t.Fatalf("run 2: the held night must be skipped quietly: %+v err=%v", s, err)
			}
			if n := x.counts(); n.conflicts != before.conflicts || n.finishRequests != before.finishRequests || n.readsAfterConflict != before.readsAfterConflict {
				t.Fatalf("run 2 rebuilt the held night: %+v, before %+v", n, before)
			}
		})
	}
}

// Reconciliation: server_scored on finish retires the entry whatever its
// marks. startUnacked, conflictReason and conflict only qualify a complete or
// a not_found; server_scored is the site's definitive refusal for the night,
// so no mark rebuilds, keeps or merges it.
func TestServerScoredReconciliationIgnoresEntryMarks(t *testing.T) {
	for name, entry := range map[string]publication{
		"startUnacked":         {StartUnacked: true},
		"baseline_match":       {ConflictReason: collisionBaselineMatch},
		"unknown_reason":       {ConflictReason: "future_unresolved"},
		"conflict":             {Conflict: true},
		"unacked_and_conflict": {StartUnacked: true, Conflict: true, ConflictReason: collisionBaselineMatch},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			hash := strings.Repeat("a", 64)
			site, srv := newScoredSite(t, f, http.StatusConflict, serverScoredBody(t), hash, f.expected)
			c := mergeConfig(t, f)
			c.SiteURL = srv.URL
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			entry.NightID, entry.Runs = f.night, 1
			st.pending[hash] = entry
			if err = st.save(); err != nil {
				t.Fatal(err)
			}
			for run := 1; run <= 2; run++ {
				s, err := Run(context.Background(), c, io.Discard)
				retired := run == 1
				if err != nil || s.Merged != 0 || retiredServerScored(s, hash) != retired || (!retired && len(s.Retired) != 0) || len(s.Pending) != 0 || s.Deferred != 0 || len(s.Failures) != 0 {
					t.Fatalf("run %d: %+v %v", run, s, err)
				}
				st, err = openState(c.StateDir)
				if err != nil {
					t.Fatal(err)
				}
				if len(st.pending) != 0 || st.failures[f.night].Reason != errServerScored.Error() {
					t.Fatalf("run %d: pending=%+v failures=%+v", run, st.pending, st.failures)
				}
				if finishes, starts, originals := site.counts(hash); finishes != 1 || starts != 0 || originals != 0 {
					t.Fatalf("run %d: finishes=%d starts=%d originals=%d", run, finishes, starts, originals)
				}
			}
		})
	}
}
