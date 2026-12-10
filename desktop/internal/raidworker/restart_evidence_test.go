package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// restartGate sits in front of a test site and answers every upload restart
// itself with status and body; any other request goes to the site unchanged.
type restartGate struct {
	srv      *httptest.Server
	mu       sync.Mutex
	restarts int
}

func newRestartGate(t *testing.T, site http.Handler, status int, body string) *restartGate {
	t.Helper()
	g := &restartGate{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(b, &control)
		if r.URL.Path == workerBase+"upload" && control.Action == "restart" {
			g.mu.Lock()
			g.restarts++
			g.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *restartGate) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.restarts
}

// PR #145 review r2, blocker 1 (old site). Run 1's start reply is lost after
// the site completed the row; officers then save rules 7 -> 8 and the night
// is no longer offered by waiting. The resume's finish answers complete, so
// nothing proves an incomplete reservation of ours: the unacked entry must
// re-establish its identity with start (here a re-score: 200 pending, uploads,
// finish), never restart. A site without S-C.2 answers restart with 400
// invalid_action, which would retire the entry as publication_stale and drop
// the rescore for good.
func TestQAUnackedOldSite(t *testing.T) {
	x, c := newRowSite(t, false)
	gate := newRestartGate(t, x.srv.Config.Handler, http.StatusBadRequest, `{"error":"invalid_action"}`)
	c.SiteURL = gate.srv.URL
	hash := x.f.expected

	s, err := Run(context.Background(), c, io.Discard)
	if err == nil || s.Merged != 0 {
		t.Fatalf("run 1 = merged %d err %v; want the lost start reply", s.Merged, err)
	}
	requireUnacked(t, "run 1", c, hash)

	x.f.scoreConfig.rules = &siteDoc{int64(8), fixtureBytes(t, "rules-body.json")}
	x.f.mu.Lock()
	x.f.ready = false // the night is no longer offered by waiting
	x.f.mu.Unlock()
	expireBackoff(t, c, x.f.night)

	s, err = Run(context.Background(), c, io.Discard)
	n := x.counts()
	if err != nil || s.Merged != 1 || len(s.Retired) != 0 || len(s.Failures) != 0 {
		t.Fatalf("run 2 = merged %d retired %v failures %v err %v; want the rescore published", s.Merged, s.Retired, s.Failures, err)
	}
	if len(n.starts) != 2 || n.puts != 4 || gate.count() != 0 {
		t.Fatalf("run 2 starts=%d puts=%d restarts=%d; want starts=2 puts=4 and no restart", len(n.starts), n.puts, gate.count())
	}
	requireEmptyJournal(t, "run 2", c)
}

// PR #145 review r2, blocker 2 (new site). A journal entry an earlier build
// flagged with the conflict bit (no identity fields) meets finish not_found:
// that proves no reservation of ours, so the rebuild goes through the normal
// start/originals classification and never asks restart. The site answers
// restart with 403 forbidden for a row that is not a merged row of ours
// (CONTRACT.md restart), which the client reads as a token refusal: asking it
// would stop every run before the queue. Run 1 retires the entry as
// app_version_kept; run 2 is an ordinary run.
func TestQALegacyAppOwnedRow(t *testing.T) {
	x := newExactConflictSite(t, nil)
	f := x.f
	f.scoreConfig = fixtureConfig(t)
	c := pipelineMergeConfig(t, f)
	gate := newRestartGate(t, x.srv.Config.Handler, http.StatusForbidden, `{"error":"forbidden"}`)
	c.SiteURL = gate.srv.URL
	hash := x.original.RawHash
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: f.night, Runs: 1, Conflict: true}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}

	s, err := Run(context.Background(), c, io.Discard)
	if errors.Is(err, ErrAuth) || err != nil || s.Merged != 0 || !retiredWith(s, hash, appVersionKept) {
		t.Fatalf("run 1 = %+v err %v; want the entry retired as %s", s, err, appVersionKept)
	}
	requireEmptyJournal(t, "run 1", c)
	if n := x.counts(); gate.count() != 0 || n.conflicts != 1 || n.starts != 0 || n.puts != 0 {
		t.Fatalf("run 1 restarts=%d conflicts=%d starts=%d puts=%d; want one start meeting the 409, no restart", gate.count(), n.conflicts, n.starts, n.puts)
	}

	s, err = Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 0 || len(s.Retired) != 0 || gate.count() != 0 {
		t.Fatalf("run 2 = %+v err %v restarts %d; want an ordinary run", s, err, gate.count())
	}
	requireEmptyJournal(t, "run 2", c)
}
