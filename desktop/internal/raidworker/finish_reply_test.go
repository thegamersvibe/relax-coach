package raidworker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// PR #144 review r2, point 2: finish's reply is publication proof after a
// 409, so an ambiguous reply is a protocol failure, never complete or
// not_found. encoding/json takes the last of duplicate (or case-folded) keys
// and leaves an earlier error string in place when a later one has another
// type, so these are refused before the reply is read.
type finishReplyCase struct {
	name   string
	status int
	body   string // HASH stands for the requested raw hash
	want   error
}

// PR #144 review r3, point 1: a reply that contradicts itself is no proof.
// The reviewer's bodies (a complete next to an error or a case-folded status,
// a not_found next to a case-folded error) and the reverse folds. A key that
// differs from status, rawHash or error only in case is refused in either
// order, and a 2xx finish reply with an error key in any case is refused.
var contradictoryFinishReplies = []finishReplyCase{
	{"complete_with_error", 200, `{"rawHash":"HASH","status":"complete","error":"parts_pending"}`, ErrProtocol},
	{"complete_then_folded_status", 200, `{"rawHash":"HASH","status":"complete","Status":"pending"}`, ErrProtocol},
	{"complete_with_error_number", 200, `{"rawHash":"HASH","status":"complete","error":42}`, ErrProtocol},
	{"not_found_then_folded_error", 404, `{"error":"not_found","Error":"parts_pending"}`, ErrProtocol},
	{"folded_status_then_complete", 200, `{"rawHash":"HASH","Status":"pending","status":"complete"}`, ErrProtocol},
	{"folded_error_then_not_found", 404, `{"Error":"parts_pending","error":"not_found"}`, ErrProtocol},
	{"complete_with_folded_error", 200, `{"rawHash":"HASH","status":"complete","ERROR":"parts_pending"}`, ErrProtocol},
	{"complete_then_folded_raw_hash", 200, `{"rawHash":"HASH","status":"complete","RawHash":"other"}`, ErrProtocol},
	{"folded_raw_hash_then_complete", 200, `{"rawhash":"other","rawHash":"HASH","status":"complete"}`, ErrProtocol},
	{"parts_pending_then_folded_error", 409, `{"error":"parts_pending","ERROR":"not_found"}`, ErrProtocol},
	{"folded_status_on_not_found", 404, `{"error":"not_found","status":"x","STATUS":"y"}`, ErrProtocol},
	// PR #144 review r4, blocker 2: an error reply that also names status or
	// rawHash (in any case) contradicts itself. The reviewer's 404 body, its
	// parts, the reverse order and folded spellings; a 409 parts_pending
	// with a status is no parts_pending either.
	{"not_found_with_complete_and_raw_hash", 404, `{"error":"not_found","status":"complete","rawHash":"h"}`, ErrProtocol},
	{"not_found_with_complete", 404, `{"error":"not_found","status":"complete"}`, ErrProtocol},
	{"not_found_with_raw_hash", 404, `{"error":"not_found","rawHash":"HASH"}`, ErrProtocol},
	{"complete_and_raw_hash_then_not_found", 404, `{"status":"complete","rawHash":"HASH","error":"not_found"}`, ErrProtocol},
	{"not_found_with_folded_complete", 404, `{"error":"not_found","Status":"complete","RAWHASH":"h"}`, ErrProtocol},
	{"parts_pending_with_status", 409, `{"error":"parts_pending","status":"pending"}`, ErrProtocol},
}

// The reviewer's 403 body and its variants: an error reply that also names
// status or rawHash is not the publication's forbidden. It refuses nothing
// in particular, so it takes the credential path (worker_auth_refused), which
// stops the run and retires nothing.
var contradictoryForbiddenReplies = []finishReplyCase{
	{"forbidden_with_complete_and_raw_hash", 403, `{"error":"forbidden","status":"complete","rawHash":"h"}`, ErrAuth},
	{"forbidden_with_complete", 403, `{"error":"forbidden","status":"complete"}`, ErrAuth},
	{"forbidden_with_raw_hash", 403, `{"error":"forbidden","rawHash":"HASH"}`, ErrAuth},
	{"complete_then_forbidden", 403, `{"status":"complete","rawHash":"HASH","error":"forbidden"}`, ErrAuth},
	{"forbidden_with_folded_complete", 403, `{"error":"forbidden","STATUS":"complete","rawhash":"h"}`, ErrAuth},
}

var finishReplyCases = append([]finishReplyCase{
	{"duplicate_status", 200, `{"rawHash":"HASH","status":"pending","status":"complete"}`, ErrProtocol},
	{"duplicate_raw_hash", 200, `{"rawHash":"HASH","rawHash":"HASH","status":"complete"}`, ErrProtocol},
	{"case_folded_status", 200, `{"rawHash":"HASH","status":"pending","Status":"complete"}`, ErrProtocol},
	{"duplicate_error", 404, `{"error":"parts_pending","error":"not_found"}`, ErrProtocol},
	{"duplicate_error_number", 404, `{"error":"not_found","error":42}`, ErrProtocol},
	{"error_number_404", 404, `{"error":5}`, ErrProtocol},
	{"error_null_409", 409, `{"error":null}`, ErrProtocol},
	// A 5xx or 429 stays a retry whatever its body says: a flaky proxy or
	// an overloaded site is not a protocol fault (hermes's ruling on #144).
	{"error_number_503_retries", 503, `{"error":5}`, ErrRetry},
	{"error_null_503_retries", 503, `{"error":null}`, ErrRetry},
	{"duplicate_error_502_retries", 502, `{"error":"not_found","error":"x"}`, ErrRetry},
	{"error_number_429_retries", 429, `{"error":5}`, ErrRetry},
	// Controls: the site's own replies, and bodies that name no error.
	{"complete", 200, `{"rawHash":"HASH","status":"complete"}`, nil},
	{"complete_extra_key", 200, `{"rawHash":"HASH","status":"complete","nightId":"x"}`, nil},
	{"status_number", 200, `{"rawHash":"HASH","status":1}`, ErrProtocol},
	{"not_found", 404, `{"error":"not_found"}`, errNotFound},
	{"not_found_wrong_status", 409, `{"error":"not_found"}`, ErrProtocol},
	{"parts_pending", 409, `{"error":"parts_pending"}`, errPartsPending},
	{"truncated", 404, `{"error":"not_fo`, ErrProtocol},
	{"proxy_page", 502, `<html>bad gateway</html>`, ErrRetry},
	// A 5xx stays a retry even with folded keys (its body is not read), and
	// unrelated extra fields, even ones that merely contain a reserved name,
	// leave a complete reply complete.
	{"folded_error_503_retries", 503, `{"error":"not_found","Error":"parts_pending"}`, ErrRetry},
	{"complete_unrelated_fields", 200, `{"rawHash":"HASH","status":"complete","errors":[],"statusText":"ok","rawHashes":["x"]}`, nil},
	// Controls: the site's own 403 and 404 with unrelated extra fields.
	{"forbidden", 403, `{"error":"forbidden"}`, errFinishForbidden},
	{"forbidden_unrelated_fields", 403, `{"error":"forbidden","message":"row belongs to another worker"}`, errFinishForbidden},
	{"not_found_unrelated_fields", 404, `{"error":"not_found","message":"no row","statusText":"x"}`, errNotFound},
}, append(contradictoryFinishReplies, contradictoryForbiddenReplies...)...)

func TestFinishReplyStrict(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	for _, tc := range finishReplyCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.ReplaceAll(tc.body, "HASH", hash))
			}))
			defer srv.Close()
			c := newClient(Config{SiteURL: srv.URL, RequestTimeout: 10 * time.Second}, testToken)
			if got := c.finish(context.Background(), hash); got != tc.want {
				t.Fatalf("finish(%d %s) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
		})
	}
}

// The reviewer's two ambiguous replies on the exact-bytes collision path:
// the night stays pending and fails with site_protocol_invalid.
func TestExactBytesConflictAmbiguousFinishStaysPending(t *testing.T) {
	for _, tc := range finishReplyCases[:5] {
		t.Run(tc.name, func(t *testing.T) {
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.ReplaceAll(tc.body, "HASH", hash))
				return true
			})
			c := mergeConfig(t, x.f)
			c.SiteURL = x.srv.URL
			s, err := Run(context.Background(), c, io.Discard)
			st, stateErr := openState(c.StateDir)
			if stateErr != nil {
				t.Fatal(stateErr)
			}
			if err == nil || s.Merged != 0 || len(st.pending) != 1 || !failedWith(s, x.f.night, ErrProtocol) || x.counts().finishRequests != 1 {
				t.Fatalf("ambiguous finish reply settled the night: %+v err=%v pending=%v finishRequests=%d", s, err, st.pending, x.counts().finishRequests)
			}
			if x.counts().starts != 0 || x.counts().puts != 0 || x.counts().finishes != 0 {
				t.Fatal("collision changed the site")
			}
		})
	}
}

// The same contradictory replies on the 409 exact-bytes path, through Run:
// never merged, never app_version_kept; the entry stays pending and the
// night fails with site_protocol_invalid.
func TestExactBytesConflictContradictoryFinishStaysPending(t *testing.T) {
	for _, tc := range contradictoryFinishReplies {
		t.Run(tc.name, func(t *testing.T) {
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.ReplaceAll(tc.body, "HASH", hash))
				return true
			})
			c := mergeConfig(t, x.f)
			c.SiteURL = x.srv.URL
			s, err := Run(context.Background(), c, io.Discard)
			st, stateErr := openState(c.StateDir)
			if stateErr != nil {
				t.Fatal(stateErr)
			}
			if err == nil || s.Merged != 0 || len(s.Retired) != 0 || len(st.pending) != 1 || x.counts().finishRequests != 1 {
				t.Fatalf("contradictory finish reply settled the night: %+v err=%v pending=%v finishRequests=%d", s, err, st.pending, x.counts().finishRequests)
			}
			if !failedWith(s, x.f.night, ErrProtocol) || st.failures[x.f.night].Reason != ErrProtocol.Error() {
				t.Fatalf("want %v, got failures=%+v marker=%+v", ErrProtocol, s.Failures, st.failures[x.f.night])
			}
			if x.counts().starts != 0 || x.counts().puts != 0 || x.counts().finishes != 0 {
				t.Fatal("collision changed the site")
			}
		})
	}
}

// The same 403 bodies through Run on the 409 exact-bytes path (an input
// match, so finish is asked): the run stops as worker_auth_refused, nothing
// is merged or retired, and pending.json on disk still holds the entry.
func TestExactBytesConflictContradictoryForbiddenStaysPending(t *testing.T) {
	for _, tc := range contradictoryForbiddenReplies {
		t.Run(tc.name, func(t *testing.T) {
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.ReplaceAll(tc.body, "HASH", hash))
				return true
			})
			c := mergeConfig(t, x.f)
			c.SiteURL = x.srv.URL
			s, err := Run(context.Background(), c, io.Discard)
			st, stateErr := openState(c.StateDir)
			if stateErr != nil {
				t.Fatal(stateErr)
			}
			if err != ErrAuth || s.Merged != 0 || len(s.Retired) != 0 || x.counts().finishRequests != 1 {
				t.Fatalf("a contradictory finish 403 was the publication's: %+v err=%v finishRequests=%d", s, err, x.counts().finishRequests)
			}
			if _, ok := st.pending[x.original.RawHash]; !ok || len(st.pending) != 1 {
				t.Fatalf("the entry is gone from pending.json: %v", st.pending)
			}
			if n := x.counts(); n.starts != 0 || n.puts != 0 || n.finishes != 0 {
				t.Fatal("collision changed the site")
			}
		})
	}
}

// The contradictory 404 and 403 bodies on reconciliation: a journal entry
// whose finish answers one is neither retired (not_found,
// publication_forbidden) nor merged; pending.json on disk keeps it. A 404 is
// site_protocol_invalid and the run goes on; a 403 stops it as
// worker_auth_refused.
func TestReconcileContradictoryErrorReplyKeepsEntry(t *testing.T) {
	const other = "0000000000000000000000000000000000000000000000000000000000000abc"
	const otherNight = "0000000000000000000000000000000000000000000000000000000000000def"
	cases := append(append([]finishReplyCase{}, contradictoryFinishReplies...), contradictoryForbiddenReplies...)
	for _, tc := range cases {
		if tc.status != 404 && tc.status != 403 {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.ReplaceAll(tc.body, "HASH", hash))
				return true
			})
			c := mergeConfig(t, x.f)
			c.SiteURL = x.srv.URL
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			st.pending[other] = publication{NightID: otherNight, Runs: 1}
			if err = st.save(); err != nil {
				t.Fatal(err)
			}
			s, err := Run(context.Background(), c, io.Discard)
			if st, err2 := openState(c.StateDir); err2 != nil {
				t.Fatal(err2)
			} else if entry, ok := st.pending[other]; !ok || entry.NightID != otherNight {
				t.Fatalf("a contradictory %d on reconciliation dropped the entry: pending=%v retired=%+v err=%v", tc.status, st.pending, s.Retired, err)
			}
			for _, r := range s.Retired {
				if r.RawHash == other {
					t.Fatalf("a contradictory %d retired the entry as %s", tc.status, r.Reason)
				}
			}
			if s.Merged != 0 {
				t.Fatalf("a contradictory %d counted merged: %+v", tc.status, s)
			}
			if tc.status == 403 && err != ErrAuth {
				t.Fatalf("a contradictory 403 must stop the run as %v, got %v", ErrAuth, err)
			}
			if tc.status == 404 && (err == ErrAuth || x.counts().conflicts != 1) {
				t.Fatalf("a contradictory 404 must not stop the run: err=%v conflicts=%d", err, x.counts().conflicts)
			}
		})
	}
}
