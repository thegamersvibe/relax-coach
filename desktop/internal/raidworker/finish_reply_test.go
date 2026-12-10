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
var finishReplyCases = []struct {
	name   string
	status int
	body   string // HASH stands for the requested raw hash
	want   error
}{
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
}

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
			if err == nil || s.Merged != 0 || len(st.pending) != 1 || !failedWith(s, x.f.night, ErrProtocol) || x.finishRequests != 1 {
				t.Fatalf("ambiguous finish reply settled the night: %+v err=%v pending=%v finishRequests=%d", s, err, st.pending, x.finishRequests)
			}
			if x.f.starts != 0 || x.f.puts != 0 || x.f.finishes != 0 {
				t.Fatal("collision changed the site")
			}
		})
	}
}
