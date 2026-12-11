package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// PR #144 review r6, blocker 1. The journal entry is saved before start with
// "startUnacked": true and keeps it until the site acknowledged the start:
// an accepted reply (200 complete, or 200 pending with uploads), or a 409
// whose originals read succeeded and was classified. While it is set, a
// hash-only finish complete is not proof of this publication (it can be an
// earlier version of the same bytes), so reconciliation rebuilds the night and
// start re-establishes the identity. These tests pin pending.json on disk
// between runs and never let Merged count the old row.

// loseReply hands the request to the site, then cuts the connection, so the
// reply never reaches the worker (a transport error after send).
func loseReply(t *testing.T, w http.ResponseWriter, r *http.Request, site http.Handler, b []byte) {
	t.Helper()
	r.Body = io.NopCloser(bytes.NewReader(b))
	site.ServeHTTP(httptest.NewRecorder(), r)
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	conn.Close()
}

// requireUnacked fails unless pending.json on disk holds hash with
// "startUnacked": true and no conflictReason.
func requireUnacked(t *testing.T, run string, c Config, hash string) {
	t.Helper()
	entry := journalEntry(t, c, hash)
	if entry == nil || string(entry["startUnacked"]) != "true" || entry["conflictReason"] != nil {
		t.Fatalf("%s: pending.json must hold the entry with \"startUnacked\": true and no conflictReason: %s", run, pendingOnDisk(t, c))
	}
}

func pendingOnDisk(t *testing.T, c Config) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(c.StateDir, "pending.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func requireEmptyJournal(t *testing.T, run string, c Config) {
	t.Helper()
	if got := pendingOnDisk(t, c); got != "{}" {
		t.Fatalf("%s: pending.json on disk is not empty: %s", run, got)
	}
}

// expireBackoff makes the night's saved retry deadline due now.
func expireBackoff(t *testing.T, c Config, night string) {
	t.Helper()
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := st.failures[night]; ok {
		f.NextRetry = time.Now().UTC().Add(-time.Minute)
		st.failures[night] = f
		if err = st.saveFailures(); err != nil {
			t.Fatal(err)
		}
	}
}

// rowSite models the site's row for the night's output hash on top of the
// fake site, as 0036's start reads it. The row is this worker token's own
// complete publication with the manifest the worker proposes: under the same
// pack (rescore false) start answers 200 complete for it (0036:362); under
// another pack revision (rescore true: the row was scored under the rules
// before the officers saved theirs) start sends the row back to pending as a
// re-score and answers 200 pending with upload keys (0036:291-298). finish
// answers complete for a complete row. Run 1's start is the lost one: the
// request never reaches the row (the connection is cut), so the row the
// worker meets afterwards is still the complete one. The row is filled in
// from that first proposal, since only it names the worker's own manifest.
type rowSite struct {
	f       *fakeSite
	srv     *httptest.Server
	rescore bool

	mu             sync.Mutex
	manifest, pack []byte // the row's manifest and pack, as sent at start
	complete       bool
	starts         [][2][]byte // every start's manifest and pack, in order
	finishRequests int
	restarts       int
}

func newRowSite(t *testing.T, rescore bool) (*rowSite, Config) {
	t.Helper()
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.scoreConfig = fixtureConfig(t)
	x := &rowSite{f: f, rescore: rescore}
	x.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action   string          `json:"action"`
			RawHash  string          `json:"rawHash"`
			Manifest json.RawMessage `json:"manifest"`
			Pack     json.RawMessage `json:"pack"`
		}
		_ = json.Unmarshal(b, &control)
		if r.URL.Path == workerBase+"upload" && control.Action == "restart" {
			// 0040:45: restart releases only a pending merged row; a complete
			// one answers upload_conflict.
			x.mu.Lock()
			x.restarts++
			complete := x.complete
			x.mu.Unlock()
			if complete {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
				return
			}
		}
		if r.URL.Path != workerBase+"upload" || (control.Action != "start" && control.Action != "finish") {
			f.serve(w, r)
			return
		}
		x.mu.Lock()
		if control.Action == "finish" {
			x.finishRequests++
			if x.complete {
				x.mu.Unlock()
				_, _ = io.WriteString(w, `{"rawHash":"`+control.RawHash+`","status":"complete"}`)
				return
			}
			x.mu.Unlock()
			reply := httptest.NewRecorder()
			f.serve(reply, r)
			if reply.Code == http.StatusOK {
				x.mu.Lock()
				x.complete = true
				x.mu.Unlock()
			}
			w.WriteHeader(reply.Code)
			_, _ = w.Write(reply.Body.Bytes())
			return
		}
		x.starts = append(x.starts, [2][]byte{append([]byte{}, control.Manifest...), append([]byte{}, control.Pack...)})
		if x.manifest == nil {
			x.manifest = append([]byte{}, control.Manifest...)
			x.pack = append([]byte{}, control.Pack...)
			if rescore {
				var p map[string]json.RawMessage
				if err := json.Unmarshal(control.Pack, &p); err != nil {
					t.Error(err)
				}
				p["revision"], _ = json.Marshal(digest([]byte("rules before the officers saved theirs")))
				x.pack, _ = json.Marshal(p)
			}
			x.complete = true
			x.mu.Unlock()
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
			return
		}
		if !bytes.Equal(control.Manifest, x.manifest) {
			x.mu.Unlock()
			t.Error("the re-start proposed another manifest than the row's")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
			return
		}
		if x.complete && bytes.Equal(control.Pack, x.pack) {
			x.mu.Unlock()
			f.mu.Lock()
			f.ready = false // a complete night is no longer waiting
			f.mu.Unlock()
			_, _ = io.WriteString(w, `{"rawHash":"`+f.expected+`","status":"complete"}`)
			return
		}
		// Re-score: the row goes back to pending with this pack.
		x.complete = false
		x.pack = append([]byte{}, control.Pack...)
		x.mu.Unlock()
		f.serve(w, r)
	}))
	t.Cleanup(x.srv.Close)
	c := pipelineMergeConfig(t, f)
	c.SiteURL = x.srv.URL
	return x, c
}

type rowCounts struct {
	starts         [][2][]byte
	finishRequests int
	complete       bool
	pack           []byte
	puts           int
}

func (x *rowSite) counts() rowCounts {
	x.mu.Lock()
	n := rowCounts{append([][2][]byte{}, x.starts...), x.finishRequests, x.complete, append([]byte{}, x.pack...), 0}
	x.mu.Unlock()
	_, n.puts, _ = x.f.published()
	return n
}

// After a lost first start reply, the re-start answers 200: the row is this
// token's own (complete), so it settles exactly once, from the re-start, and
// only after start re-established the identity. Under the same pack the
// re-start answers complete: merged once, the same intent proposed twice, no
// upload. Under another pack revision it is a re-score: the worker uploads and
// finishes, merged once, and the row then holds the new revision. Either way
// run 2's hash-only finish complete (the old row) is not what is counted.
func TestLostStartReplyRestartAccepted(t *testing.T) {
	for name, rescore := range map[string]bool{"complete": false, "rescore": true} {
		t.Run(name, func(t *testing.T) {
			x, c := newRowSite(t, rescore)
			hash := x.f.expected
			s, err := Run(context.Background(), c, io.Discard)
			if err == nil || s.Merged != 0 || s.ScoreConfig == nil || s.ScoreConfig.Rules != "hosted:7" {
				t.Fatalf("run 1: the lost start reply must leave the publication unsettled under the saved rules: %+v err=%v", s, err)
			}
			if n := x.counts(); len(n.starts) != 1 || n.finishRequests != 0 || n.puts != 0 {
				t.Fatalf("run 1 fixture: one lost start, nothing else: starts=%d finish=%d puts=%d", len(n.starts), n.finishRequests, n.puts)
			}
			requireUnacked(t, "run 1", c, hash)
			oldPack := x.counts().pack

			s, err = Run(context.Background(), c, io.Discard)
			n := x.counts()
			if err != nil || s.Merged != 1 || len(s.Retired) != 0 || len(s.Failures) != 0 {
				t.Fatalf("run 2: the re-start must settle the publication once: %+v err=%v", s, err)
			}
			if len(n.starts) != 2 || !bytes.Equal(n.starts[0][0], n.starts[1][0]) || !bytes.Equal(n.starts[0][1], n.starts[1][1]) {
				t.Fatalf("run 2 settled without re-establishing the identity (the same intent proposed again): starts=%d", len(n.starts))
			}
			if !rescore && (n.puts != 0 || n.finishRequests != 1 || !bytes.Equal(n.pack, oldPack)) {
				t.Fatalf("run 2: a 200 complete re-start needs no upload: puts=%d finish=%d", n.puts, n.finishRequests)
			}
			if rescore && (n.puts == 0 || n.finishRequests != 2 || !n.complete || !bytes.Equal(n.pack, n.starts[1][1]) || bytes.Equal(n.pack, oldPack)) {
				t.Fatalf("run 2: the re-score must upload, finish and publish the new revision: puts=%d finish=%d complete=%t new=%t", n.puts, n.finishRequests, n.complete, bytes.Equal(n.pack, n.starts[1][1]))
			}
			requireEmptyJournal(t, "run 2", c)
			if st, e := openState(c.StateDir); e != nil || len(st.failures) != 0 {
				t.Fatalf("run 2 kept the night's failure: %v", e)
			}

			before := x.counts()
			s, err = Run(context.Background(), c, io.Discard)
			if after := x.counts(); err != nil || s.Merged != 0 || len(after.starts) != len(before.starts) || after.finishRequests != before.finishRequests {
				t.Fatalf("run 3: the settled night must not be counted or started again: %+v err=%v", s, err)
			}
			requireEmptyJournal(t, "run 3", c)
		})
	}
}

// lossySite wraps an exactConflictSite: while lose409 is set the site takes
// each start (and answers 409) but the reply is lost; while fail503 is set the
// originals read that follows a 409 start answers 503.
type lossySite struct {
	x                *exactConflictSite
	srv              *httptest.Server
	mu               sync.Mutex
	lose409, fail503 bool
	justConflicted   bool
	lost, failed     int
}

func newLossySite(t *testing.T, x *exactConflictSite, c *Config) *lossySite {
	t.Helper()
	l := &lossySite{x: x}
	site := x.srv.Config.Handler
	l.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(b, &control)
		l.mu.Lock()
		switch {
		case r.URL.Path == workerBase+"upload" && control.Action == "start":
			l.justConflicted = true
			if l.lose409 {
				l.lost++
				l.mu.Unlock()
				loseReply(t, w, r, site, b)
				return
			}
		case r.URL.Path == workerBase+"originals" && l.justConflicted:
			l.justConflicted = false
			if l.fail503 {
				l.failed++
				l.mu.Unlock()
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":"try_again"}`)
				return
			}
		}
		l.mu.Unlock()
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(l.srv.Close)
	c.SiteURL = l.srv.URL
	return l
}

func (l *lossySite) set(lose409, fail503 bool) {
	l.mu.Lock()
	l.lose409, l.fail503 = lose409, fail503
	l.mu.Unlock()
}

func (l *lossySite) losses() (lost, failed int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lost, l.failed
}

// After a lost first start reply, the re-start answers 409 and its originals
// read classifies the matching original. A baseline (this token's earlier
// merged output: finish answers complete) retires as worker_version_kept in
// run 2, never merged. An input (the app's upload: finish not_found) is no
// worker row: reconciliation retires the entry as publication_not_found and
// the night, due again, is classified app_version_kept in the same run.
func TestLostStartReplyRestartConflictClassified(t *testing.T) {
	for _, role := range []string{"baseline", appInputRole} {
		t.Run(role, func(t *testing.T) {
			var x *exactConflictSite
			var c Config
			kept := appVersionKept
			if role == "baseline" {
				x, c = baselineCollisionSite(t)
				kept = workerVersionKept
			} else {
				x = newExactConflictSite(t, nil) // finish: the fake site's 404 not_found
				x.f.scoreConfig = fixtureConfig(t)
				c = pipelineMergeConfig(t, x.f)
			}
			l := newLossySite(t, x, &c)
			hash, night := x.original.RawHash, x.f.night
			l.set(true, false)
			s, err := Run(context.Background(), c, io.Discard)
			if lost, _ := l.losses(); err == nil || s.Merged != 0 || lost != 1 || x.counts().finishRequests != 0 || x.counts().readsAfterConflict != 0 {
				t.Fatalf("run 1 fixture: one start whose reply is lost, nothing after it: %+v err=%v lost=%d counts=%+v", s, err, lost, x.counts())
			}
			requireUnacked(t, "run 1", c, hash)

			l.set(false, false)
			if role == appInputRole {
				expireBackoff(t, c, night)
			}
			s, err = Run(context.Background(), c, io.Discard)
			st, stateErr := openState(c.StateDir)
			if stateErr != nil {
				t.Fatal(stateErr)
			}
			if err != nil || s.Merged != 0 || len(s.Failures) != 0 || len(st.pending) != 0 {
				t.Fatalf("run 2: the classified 409 settles, never merged: %+v err=%v pending=%v", s, err, st.pending)
			}
			last := s.Retired[len(s.Retired)-1]
			if last.RawHash != hash || last.Reason != kept || st.failures[night].Reason != kept {
				t.Fatalf("run 2: want the entry retired as %s: retired=%+v failures=%+v", kept, s.Retired, st.failures)
			}
			if role == "baseline" && len(s.Retired) != 1 {
				t.Fatalf("run 2: the baseline entry retires once: %+v", s.Retired)
			}
			if role == appInputRole && (len(s.Retired) != 2 || s.Retired[0].Reason != errNotFound.Error()) {
				t.Fatalf("run 2: the input entry retires on not_found, then the rebuild keeps the app version: %+v", s.Retired)
			}
			if n := x.counts(); n.conflicts != 2 || n.starts != 0 || n.puts != 0 || n.finishes != 0 {
				t.Fatalf("run 2: one re-start meeting the 409, nothing published: %+v", n)
			}
			requireEmptyJournal(t, "run 2", c)

			s, err = Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 0 || len(s.Retired) != 0 || x.counts().conflicts != 2 {
				t.Fatalf("run 3: the held night is skipped quietly: %+v err=%v", s, err)
			}
			requireEmptyJournal(t, "run 3", c)
		})
	}
}

// The reviewer's first interruption: the 409's originals read answers 503.
// Run 1 is retry_required with the entry unacknowledged. Run 2's
// reconciliation finish answers complete for the hash (this token's old
// baseline row): not merged, the night is rebuilt, the 409's read fails
// again, and the entry stays unacknowledged. Once the read succeeds (run 3,
// the backoff due) the 409 is classified and the entry retires as
// worker_version_kept. Merged stays 0 throughout.
func TestUnackedStartAfterConflictOriginalsUnavailable(t *testing.T) {
	x, c := baselineCollisionSite(t)
	l := newLossySite(t, x, &c)
	hash, night := x.original.RawHash, x.f.night
	l.set(false, true)
	s, err := Run(context.Background(), c, io.Discard)
	if _, failed := l.losses(); err != ErrRetry || s.Merged != 0 || failed != 1 || x.counts().conflicts != 1 || x.counts().finishRequests != 0 {
		t.Fatalf("run 1 fixture: a 409 whose originals read answers 503: %+v err=%v failed=%d counts=%+v", s, err, failed, x.counts())
	}
	requireUnacked(t, "run 1", c, hash)

	s, err = Run(context.Background(), c, io.Discard)
	if _, failed := l.losses(); err == nil || s.Merged != 0 || len(s.Retired) != 0 || failed != 2 || x.counts().conflicts != 2 || x.counts().finishRequests != 1 {
		t.Fatalf("run 2: the old baseline's complete must not settle an unacknowledged start: %+v err=%v failed=%d counts=%+v", s, err, failed, x.counts())
	}
	requireUnacked(t, "run 2", c, hash)

	l.set(false, false)
	expireBackoff(t, c, night)
	s, err = Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 0 || !retiredWith(s, hash, workerVersionKept) || x.counts().conflicts != 3 {
		t.Fatalf("run 3: the classified 409 must retire the entry as %s: %+v err=%v counts=%+v", workerVersionKept, s, err, x.counts())
	}
	requireEmptyJournal(t, "run 3", c)
	if n := x.counts(); n.starts != 0 || n.puts != 0 || n.finishes != 0 {
		t.Fatalf("nothing may be published: %+v", n)
	}
}

// The reviewer's second interruption: start's 409 reply is lost (transport
// error after send). Run 1 is transfer_incomplete with the entry
// unacknowledged; run 2's complete for the hash (the old baseline row) is not
// merged, the rebuilt start's 409 reply is lost again, and the entry stays
// unacknowledged. When the reply arrives (run 3) the 409 is classified and the
// entry retires as worker_version_kept.
func TestUnackedStartAfterLostConflictReply(t *testing.T) {
	x, c := baselineCollisionSite(t)
	l := newLossySite(t, x, &c)
	hash, night := x.original.RawHash, x.f.night
	l.set(true, false)
	s, err := Run(context.Background(), c, io.Discard)
	if lost, _ := l.losses(); err != ErrTransfer || s.Merged != 0 || lost != 1 || x.counts().conflicts != 1 || x.counts().finishRequests != 0 {
		t.Fatalf("run 1 fixture: a 409 whose reply is lost: %+v err=%v lost=%d counts=%+v", s, err, lost, x.counts())
	}
	requireUnacked(t, "run 1", c, hash)

	s, err = Run(context.Background(), c, io.Discard)
	if lost, _ := l.losses(); err == nil || s.Merged != 0 || len(s.Retired) != 0 || lost != 2 || x.counts().conflicts != 2 || x.counts().finishRequests != 1 {
		t.Fatalf("run 2: the old baseline's complete must not settle an unacknowledged start: %+v err=%v lost=%d counts=%+v", s, err, lost, x.counts())
	}
	requireUnacked(t, "run 2", c, hash)

	l.set(false, false)
	expireBackoff(t, c, night)
	s, err = Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 0 || !retiredWith(s, hash, workerVersionKept) || x.counts().conflicts != 3 {
		t.Fatalf("run 3: the classified 409 must retire the entry as %s: %+v err=%v counts=%+v", workerVersionKept, s, err, x.counts())
	}
	requireEmptyJournal(t, "run 3", c)
	if n := x.counts(); n.starts != 0 || n.puts != 0 || n.finishes != 0 {
		t.Fatalf("nothing may be published: %+v", n)
	}
}

// Encoding: "startUnacked" round-trips through this build's journal, and an
// entry without it is written exactly as main writes it. A decoder that does
// not know the key (main's publication shape) reads the entry unchanged.
func TestStartUnackedJournalEncodingCompatible(t *testing.T) {
	const night = "0000000000000000000000000000000000000000000000000000000000000def"
	for _, body := range []string{
		`{"nightId":"` + night + `","runs":2}`,
		`{"nightId":"` + night + `","runs":2,"startUnacked":true}`,
		`{"nightId":"` + night + `","runs":2,"conflictReason":"baseline_match"}`,
	} {
		var p publication
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		if b, err := json.Marshal(p); err != nil || string(b) != body {
			t.Fatalf("the entry does not round-trip: %s -> %s %v", body, b, err)
		}
		var old struct {
			NightID string `json:"nightId,omitempty"`
			Runs    int    `json:"runs"`
		}
		if err := json.Unmarshal([]byte(body), &old); err != nil || old.NightID != night || old.Runs != 2 {
			t.Fatalf("main's decoder cannot read %s: %+v %v", body, old, err)
		}
	}
}
