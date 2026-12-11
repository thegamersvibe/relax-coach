package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
)

// Two runs (PR #144 review, point 1). Run 1's start reaches the site and its
// reply is lost, so the publication stays in pending.json. The officers then
// save rules, so run 2 rebuilds the night with another config: another pack.
// The site holds run 1's pending row for the same raw hash with the old pack
// and answers 409 upload_conflict (0028_raid_log_hardening.sql:450-459). The
// raw output is byte-identical to a verified original, which proves the log
// exists, not that this night was published: the night must stay pending,
// not be counted merged, and nothing on the site or in the journal is lost.
func TestResumedConflictAfterRulesSaveStaysPending(t *testing.T) {
	raw := workerAbsorbLog(t, rules(t), 0)
	// Source 0 is exactly the night's bytes, so the conflict's originals
	// re-read finds the output hash among the verified sources.
	f := newFakeSite(t, syntheticNightSegment(t, raw), withNextSession(t, raw))
	f.scoreConfig = &fakeScoreConfig{} // run 1: no saved rules or baseline
	original := append([]Source{}, f.sources...)
	if f.sources[0].Manifest.RawHash != f.expected {
		t.Fatal("fixture: the night output must equal source 0")
	}
	// The handler's own counters are guarded by mu: the hijacked start reply
	// leaves no reply that orders the test's reads after its writes.
	var mu sync.Mutex
	var runOnePack []byte
	lost, conflicts, conflictReads := true, 0, 0
	counted := func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return conflicts, conflictReads
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action string          `json:"action"`
			Pack   json.RawMessage `json:"pack"`
		}
		_ = json.Unmarshal(b, &control)
		mu.Lock()
		if r.URL.Path == workerBase+"originals" && conflicts > 0 {
			conflictReads++
		}
		mu.Unlock()
		if r.URL.Path == workerBase+"upload" && control.Action == "start" {
			mu.Lock()
			first := lost
			lost = false
			if first {
				runOnePack = append([]byte{}, control.Pack...)
			}
			conflict := !first && !bytes.Equal(control.Pack, runOnePack)
			if conflict {
				conflicts++
			}
			mu.Unlock()
			if first {
				// The site takes the start; the reply never reaches the worker.
				f.serve(httptest.NewRecorder(), r)
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			if conflict {
				// The pending row for this raw hash carries run 1's bundle.
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
				return
			}
		}
		f.serve(w, r)
	}))
	defer srv.Close()
	c := pipelineMergeConfig(t, f)
	c.SiteURL = srv.URL

	s1, err1 := Run(context.Background(), c, io.Discard)
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	// The fake site's fields are written by its handler goroutines; read them
	// under its lock (the hijacked start reply gives no happens-before edge).
	f.mu.Lock()
	starts, runOneManifest := f.starts, f.manifest
	f.mu.Unlock()
	if s1.Merged != 0 || starts != 1 || st.pending[f.expected].NightID != f.night {
		t.Fatalf("run 1: the lost start reply must leave the publication pending: %+v err=%v starts=%d pending=%v", s1, err1, starts, st.pending)
	}

	// Between the runs the officers save rules (revision 7, enchants off).
	f.mu.Lock()
	f.scoreConfig = fixtureConfig(t)
	f.mu.Unlock()
	s2, err2 := Run(context.Background(), c, io.Discard)
	if st, err = openState(c.StateDir); err != nil {
		t.Fatal(err)
	}
	// With the score-mode change (A3) the pending entry records the config
	// identity it was started under. Run 2 sees that the saved rules changed
	// it, rebuilds, and asks the site to restart the stale reservation before
	// any new start. This fake site has no restart action (404), so the
	// worker retires the entry as publication_stale: it never sends the
	// rebuilt start, so the 409 path is not reached and nothing can be
	// counted merged. The night returns through waiting.
	conflicted, reads := counted()
	if conflicted != 0 || s2.ScoreConfig == nil || s2.ScoreConfig.Rules != "hosted:7" {
		t.Fatalf("run 2 must see the changed config and not start again: conflicts=%d reads=%d note=%+v err=%v", conflicted, reads, s2.ScoreConfig, err2)
	}
	if s2.Merged != 0 {
		t.Fatalf("run 2 counted an unfinished publication as merged: %+v err=%v", s2, err2)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.puts != 0 || f.finishes != 0 || !reflect.DeepEqual(f.manifest, runOneManifest) || !reflect.DeepEqual(f.sources, original) {
		t.Fatalf("run 2 changed the site: puts=%d finishes=%d", f.puts, f.finishes)
	}
	if len(s2.Retired) != 1 || s2.Retired[0].RawHash != f.expected || s2.Retired[0].Reason != errPublicationStale.Error() || len(st.pending) != 0 {
		t.Fatalf("run 2 must retire the stale publication: retired=%+v pending=%v", s2.Retired, st.pending)
	}
}
