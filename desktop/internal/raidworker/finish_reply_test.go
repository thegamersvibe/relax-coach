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
}, contradictoryFinishReplies...)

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
