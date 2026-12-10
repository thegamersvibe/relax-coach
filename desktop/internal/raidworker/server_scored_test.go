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
	"strings"
	"sync"
	"testing"
	"time"
)

// The score-publish contract: with the site's server-scoring switch on, the
// merge path's upload finish for a server-scored night answers
// 409 server_scored (the app confirm's fixture body, byte for byte).
func serverScoredBody(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "score-publish", "app-confirm-409-server-scored.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// scoredSite wraps fakeSite: finish for a hash in scored answers status with
// body; every other request reaches the fake site. It counts the control
// actions and originals reads (a rebuild).
type scoredSite struct {
	mu        sync.Mutex
	scored    map[string]bool
	status    int
	body      []byte
	finishes  map[string]int
	starts    int
	originals int
}

func newScoredSite(t *testing.T, f *fakeSite, status int, body []byte, hashes ...string) (*scoredSite, *httptest.Server) {
	t.Helper()
	s := &scoredSite{scored: map[string]bool{}, status: status, body: body, finishes: map[string]int{}}
	for _, h := range hashes {
		s.scored[h] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct{ Action, RawHash string }
		_ = json.Unmarshal(b, &control)
		s.mu.Lock()
		if strings.HasSuffix(r.URL.Path, "originals") {
			s.originals++
		}
		if control.Action == "start" {
			s.starts++
		}
		if control.Action == "finish" {
			s.finishes[control.RawHash]++
			if s.scored[control.RawHash] {
				s.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(s.status)
				_, _ = w.Write(s.body)
				return
			}
		}
		s.mu.Unlock()
		f.serve(w, r)
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *scoredSite) counts(hash string) (finishes, starts, originals int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finishes[hash], s.starts, s.originals
}

func retiredServerScored(s Summary, hash string) bool {
	return len(s.Retired) == 1 && s.Retired[0] == RetiredPublication{hash, "server_scored"}
}

func expireHolds(t *testing.T, dir string) {
	t.Helper()
	st, err := openState(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id, f := range st.failures {
		f.NextRetry = time.Now().Add(-time.Second)
		st.failures[id] = f
	}
	if err := st.saveFailures(); err != nil {
		t.Fatal(err)
	}
}

// Merge path: a fresh merge's finish meets 409 server_scored. The journal
// entry is retired as server_scored (never merged), and the night, which the
// site's waiting list keeps offering, is not rebuilt on the next run.
func TestServerScoredMergeFinishRetires(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	site, srv := newScoredSite(t, f, http.StatusConflict, serverScoredBody(t), f.expected)
	c := mergeConfig(t, f)
	c.SiteURL = srv.URL
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 0 || !retiredServerScored(s, f.expected) || len(s.Pending) != 0 || len(s.Failures) != 0 || s.Deferred != 0 {
		t.Fatalf("run 1: %+v %v", s, err)
	}
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.pending) != 0 {
		t.Fatalf("journal entry kept: %+v", st.pending)
	}
	if hold, ok := st.failures[f.night]; !ok || hold.Reason != "server_scored" || !time.Now().Before(hold.NextRetry) {
		t.Fatalf("night not held: %+v", st.failures)
	}
	finishes, starts, originals := site.counts(f.expected)
	if finishes != 1 || starts != 1 {
		t.Fatalf("run 1 finishes=%d starts=%d", finishes, starts)
	}
	s, err = Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 0 || len(s.Retired) != 0 || len(s.Pending) != 0 || s.Deferred != 0 || len(s.Failures) != 0 {
		t.Fatalf("run 2: %+v %v", s, err)
	}
	if f2, s2, o2 := site.counts(f.expected); f2 != 1 || s2 != 1 || o2 != originals {
		t.Fatalf("run 2 rebuilt or re-sent finish: finishes=%d starts=%d originals=%d->%d", f2, s2, originals, o2)
	}
	// After the hold the night is checked again, once.
	expireHolds(t, c.StateDir)
	s, err = Run(context.Background(), c, io.Discard)
	if err != nil || !retiredServerScored(s, f.expected) {
		t.Fatalf("run 3: %+v %v", s, err)
	}
	if f3, _, _ := site.counts(f.expected); f3 != 2 {
		t.Fatalf("recheck finishes=%d", f3)
	}
}

// Reconciliation: a pending journal entry's finish meets 409 server_scored.
// Retired without a rebuild, and the night stays held on the next run.
func TestServerScoredReconciliationRetires(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	hash := strings.Repeat("a", 64)
	site, srv := newScoredSite(t, f, http.StatusConflict, serverScoredBody(t), hash, f.expected)
	c := mergeConfig(t, f)
	c.SiteURL = srv.URL
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: f.night}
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
		if len(st.pending) != 0 || st.failures[f.night].Reason != "server_scored" {
			t.Fatalf("run %d: pending=%+v failures=%+v", run, st.pending, st.failures)
		}
		if finishes, starts, originals := site.counts(hash); finishes != 1 || starts != 0 || originals != 0 {
			t.Fatalf("run %d: finishes=%d starts=%d originals=%d", run, finishes, starts, originals)
		}
	}
}

// Only the site's 409 server_scored settles an entry. The same code on a
// retryable or malformed status keeps it, and a 401/403 still stops the run.
func TestServerScoredOnlyAuthoritative409(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   error
	}{
		{"backend_503", 503, ErrRetry},
		{"bad_request_400", 400, ErrRetry},
		{"forbidden_403", 403, ErrAuth},
		{"unauthorized_401", 401, ErrAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			hash := strings.Repeat("a", 64)
			_, srv := newScoredSite(t, f, tc.status, serverScoredBody(t), hash)
			c := mergeConfig(t, f)
			c.SiteURL, c.MaxJobs = srv.URL, 1
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			st.pending[hash] = publication{}
			if err = st.save(); err != nil {
				t.Fatal(err)
			}
			s, err := Run(context.Background(), c, io.Discard)
			if err != tc.want || len(s.Retired) != 0 {
				t.Fatalf("%+v %v", s, err)
			}
			st, err = openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			if _, kept := st.pending[hash]; !kept {
				t.Fatal("non-authoritative server_scored retired the entry")
			}
		})
	}
}

// Only upload finish may carry 409 server_scored (score-publish contract).
// Any other worker call answering it is a protocol error, so a callee that
// assumes "finish said this" can never be reached from another call.
func TestServerScoredMappedOnlyForFinish(t *testing.T) {
	body := serverScoredBody(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	c := newClient(Config{SiteURL: srv.URL, RequestTimeout: 5 * time.Second}, "test-token")
	ctx := context.Background()
	if e := c.call(ctx, "upload", map[string]any{"action": "finish", "rawHash": strings.Repeat("a", 64)}, nil); e != errServerScored {
		t.Fatalf("finish: want %v, got %v", errServerScored, e)
	}
	for name, call := range map[string]struct {
		path string
		body any
	}{
		"upload_start":     {"upload", map[string]any{"action": "start"}},
		"upload_verify":    {"upload", map[string]any{"action": "verify_jobs"}},
		"upload_no_action": {"upload", map[string]any{}},
		"waiting":          {"waiting", map[string]any{}},
		"originals":        {"originals", map[string]any{"nightId": "n"}},
		"ping_get":         {"ping", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if e := c.call(ctx, call.path, call.body, nil); e != ErrProtocol {
				t.Fatalf("%s answering 409 server_scored: want %v, got %v", name, ErrProtocol, e)
			}
		})
	}
}
