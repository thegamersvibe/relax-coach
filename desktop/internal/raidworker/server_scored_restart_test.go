package raidworker

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"
)

// heldOneDay fails unless the journal is empty and night is held as
// server_scored until one day
// after the run (between before and after, one second of slack).
func heldOneDay(t *testing.T, dir, night string, before, after time.Time) {
	t.Helper()
	st, err := openState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.pending) != 0 {
		t.Fatalf("journal entry kept: %+v", st.pending)
	}
	hold, ok := st.failures[night]
	if !ok || hold.Reason != errServerScored.Error() || hold.NextRetry.Before(before.Add(24*time.Hour-time.Second)) || hold.NextRetry.After(after.Add(24*time.Hour+time.Second)) {
		t.Fatalf("night not held one day: %+v (run %v..%v)", st.failures, before, after)
	}
}

// The review's probe on the tree with score mode and restart (#145): a pending
// entry another build journaled for the night's real output hash (its engine
// differs, so a parts_pending finish restarts it: the parts_pending control)
// gets a clean 409 server_scored from its reconciliation finish. It retires
// once as server_scored, its night is held one day, the journal is empty, and
// finish is sent once: no restart, no start, no originals read (no rebuild),
// and the next run neither rebuilds nor asks again. The duplicate-key variant of the same reply stays a protocol
// error: the entry is kept, nothing is held and nothing is restarted.
func TestServerScoredReconciliationProbeWithRestart(t *testing.T) {
	for name, body := range map[string][]byte{
		"clean":         nil, // the contract's fixture body
		"duplicate_key": []byte(`{"error":"server_scored","error":"sources_changed"}`),
		"parts_pending": []byte(`{"error":"parts_pending"}`), // control: the same entry restarts
	} {
		t.Run(name, func(t *testing.T) {
			if body == nil {
				body = serverScoredBody(t)
			}
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			f.score = &fakeScore{calls: map[string]int{}, restartSupported: true, restartMode: restartDelete}
			hash := f.expected // the night's rebuild yields it, so a resume reaches restart
			site, srv := newScoredSite(t, f, http.StatusConflict, body, hash)
			c := mergeConfig(t, f)
			c.SiteURL = srv.URL
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			st.pending[hash] = publication{NightID: f.night, Engine: "raid-worker-old"}
			if err = st.save(); err != nil {
				t.Fatal(err)
			}
			before := time.Now()
			s, err := Run(context.Background(), c, io.Discard)
			after := time.Now()
			finishes, starts, originals := site.counts(hash)
			if name == "parts_pending" {
				// The control: the same entry and site restart it, so the
				// probe's "no restart" below is the reply's doing.
				// Its rebuild reads the originals, so the counter the clean
				// case asserts zero is live here.
				if f.restarts != 1 || s.Restarted != 1 || len(s.Retired) != 0 || len(s.Pending) != 1 || originals == 0 {
					t.Fatalf("control did not restart: restarts=%d originals=%d %+v %v", f.restarts, originals, s, err)
				}
				return
			}
			if name == "duplicate_key" {
				// finish reads the reply as ErrProtocol (TestServerScoredStrictReply);
				// the entry is kept and nothing is restarted or merged. waiting
				// still offers the night, and its rebuild (the same hash) meets
				// the same reply: the night fails as site_protocol_invalid.
				if err != ErrProtocol || len(s.Retired) != 0 || len(s.Pending) != 1 || s.Merged != 0 || s.Restarted != 0 || f.restarts != 0 || finishes == 0 {
					t.Fatalf("%+v %v finishes=%d starts=%d", s, err, finishes, starts)
				}
				st, err = openState(c.StateDir)
				if err != nil {
					t.Fatal(err)
				}
				if _, kept := st.pending[hash]; !kept {
					t.Fatalf("duplicate-key reply dropped the entry: %+v", st.pending)
				}
				if hold, held := st.failures[f.night]; held && hold.Reason == errServerScored.Error() {
					t.Fatalf("duplicate-key reply held the night: %+v", hold)
				}
				return
			}
			if f.restarts != 0 || finishes != 1 || starts != 0 || originals != 0 {
				t.Fatalf("finishes=%d starts=%d originals=%d restarts=%d", finishes, starts, originals, f.restarts)
			}
			if err != nil || s.Merged != 0 || s.Restarted != 0 || !retiredServerScored(s, hash) || len(s.Failures) != 0 || s.Deferred != 0 {
				t.Fatalf("run 1: %+v %v", s, err)
			}
			heldOneDay(t, c.StateDir, f.night, before, after)
			s, err = Run(context.Background(), c, io.Discard)
			if err != nil || len(s.Retired) != 0 || s.Merged != 0 || s.Deferred != 0 || len(s.Failures) != 0 {
				t.Fatalf("run 2: %+v %v", s, err)
			}
			if f2, s2, o2 := site.counts(hash); f2 != 1 || s2 != 0 || o2 != 0 || f.restarts != 0 {
				t.Fatalf("run 2 asked again: finishes=%d starts=%d originals=%d restarts=%d", f2, s2, o2, f.restarts)
			}
		})
	}
}

// #145's restarted path (D1): the entry's reconciliation finish answers
// parts_pending and its engine is another build's, so the resume restarts.
// restart answers restarted (the amended contract), and the fresh start still
// answers 409 upload_conflict because the site holds a complete original with
// these exact bytes. The finish asked after that 409 answers 409
// server_scored. That is the site's refusal for the night, not a stale
// reservation: the entry retires as server_scored and the night is held one
// day, in that run, before the restarted 409 could retire it as
// publication_stale. Input and baseline originals alike.
func TestServerScoredAfterRestartedStartConflict(t *testing.T) {
	for _, role := range []string{appInputRole, "baseline"} {
		t.Run(role, func(t *testing.T) {
			body := serverScoredBody(t)
			finishes := 0
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				finishes++ // under the handler; one request at a time
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				if finishes == 1 {
					_, _ = io.WriteString(w, `{"error":"parts_pending"}`)
					return true
				}
				_, _ = w.Write(body)
				return true
			})
			f := x.f
			f.sources[0].Role = role
			f.score = &fakeScore{calls: map[string]int{}, restartSupported: true, restartMode: restartDelete}
			c := mergeConfig(t, f)
			c.SiteURL = x.srv.URL
			hash := x.original.RawHash
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			st.pending[hash] = publication{NightID: f.night, Engine: "raid-worker-old"}
			if err = st.save(); err != nil {
				t.Fatal(err)
			}
			before := time.Now()
			s, err := Run(context.Background(), c, io.Discard)
			after := time.Now()
			if err != nil || s.Merged != 0 || s.Restarted != 1 || !retiredServerScored(s, hash) || len(s.Failures) != 0 || s.Deferred != 0 || len(s.Pending) != 0 {
				t.Fatalf("run 1: %+v %v", s, err)
			}
			if n := x.counts(); f.restarts != 1 || n.conflicts != 1 || n.finishRequests != 2 || n.puts != 0 {
				t.Fatalf("run 1: restarts=%d %+v", f.restarts, n)
			}
			heldOneDay(t, c.StateDir, f.night, before, after)
			// The held night is skipped quietly: no restart, start or finish.
			prior := x.counts()
			s, err = Run(context.Background(), c, io.Discard)
			if err != nil || len(s.Retired) != 0 || s.Merged != 0 || s.Restarted != 0 || s.Deferred != 0 || len(s.Failures) != 0 {
				t.Fatalf("run 2: %+v %v", s, err)
			}
			if n := x.counts(); f.restarts != 1 || n.conflicts != prior.conflicts || n.finishRequests != prior.finishRequests {
				t.Fatalf("run 2 asked again: restarts=%d %+v", f.restarts, n)
			}
		})
	}
}

// A hash this run retired as server_scored is never restarted or started
// again in that run. The entry is a pre-r1 hash-only one (no night to hold)
// that another build journaled, on a site that serves restart: its
// reconciliation finish answers server_scored, and waiting then offers its
// night, whose rebuild yields the same hash. The worker holds the night and
// sends neither restart, start nor a second finish; the hash is reported once.
func TestServerScoredHashNeverRestartedInRun(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.score = &fakeScore{calls: map[string]int{}, restartSupported: true, restartMode: restartDelete}
	site, srv := newScoredSite(t, f, http.StatusConflict, serverScoredBody(t), f.expected)
	c := mergeConfig(t, f)
	c.SiteURL = srv.URL
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[f.expected] = publication{Engine: "raid-worker-old", StartUnacked: true}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	s, err := Run(context.Background(), c, io.Discard)
	after := time.Now()
	if err != nil || s.Merged != 0 || s.Restarted != 0 || !retiredServerScored(s, f.expected) || len(s.Failures) != 0 || s.Deferred != 0 {
		t.Fatalf("%+v %v", s, err)
	}
	finishes, starts, originals := site.counts(f.expected)
	if originals == 0 {
		t.Fatal("waiting did not rebuild the night")
	}
	if f.restarts != 0 || starts != 0 || finishes != 1 {
		t.Fatalf("restarts=%d starts=%d finishes=%d", f.restarts, starts, finishes)
	}
	heldOneDay(t, c.StateDir, f.night, before, after)
}
