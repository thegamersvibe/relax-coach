package raidworker

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDryRunPrintsUnexecutedActions(t *testing.T) {
	c := configFor(t, "http://127.0.0.1:1")
	c.DryRun = true
	var b bytes.Buffer
	_, e := Run(context.Background(), c, &b)
	if e != nil || !strings.Contains(b.String(), "verify queued whole files") {
		t.Fatal("dry run did not explain its actions")
	}
}
func TestPendingSettlementRetryIsNotSilentSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case workerBase + "ping":
			io.WriteString(w, `{"ok":true}`)
		case workerBase + "waiting":
			io.WriteString(w, `{"nights":[],"next":null}`)
		default:
			var b bytes.Buffer
			io.Copy(&b, r.Body)
			if strings.Contains(b.String(), "verify_jobs") {
				io.WriteString(w, `{"jobs":[],"next":null}`)
			} else {
				w.WriteHeader(503)
				io.WriteString(w, `{"error":"try_again"}`)
			}
		}
	}))
	defer srv.Close()
	c := configFor(t, srv.URL)
	st, e := openState(c.StateDir)
	if e != nil {
		t.Fatal(e)
	}
	st.pending[strings.Repeat("a", 64)] = publication{}
	if e = st.save(); e != nil {
		t.Fatal(e)
	}
	s, e := Run(context.Background(), c, io.Discard)
	if e != ErrRetry || s.Deferred != 1 {
		t.Fatalf("silent pending job: %+v %v", s, e)
	}
}
