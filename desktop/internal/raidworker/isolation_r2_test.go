package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestFailureBackoffCapsByReason(t *testing.T) {
	for _, cause := range failureReasons {
		t.Run(cause.Error(), func(t *testing.T) {
			st, err := openState(filepath.Join(t.TempDir(), "state"))
			if err != nil {
				t.Fatal(err)
			}
			id := sum([]byte("invented failing night"))
			for attempt := 1; attempt <= 20; attempt++ {
				before := time.Now()
				value := cause
				if cause == ErrTrimDifference {
					value = &trimDifference{Field: "gameBuild"}
				}
				failure, err := st.failNight(id, value, nil)
				if err != nil {
					t.Fatal(err)
				}
				// Deterministic for the same bytes: a changed trimmed identity, an ambiguous run clock and
				// the three pipeline pack refusals wait up to a day, like identity.
				cap := time.Hour
				switch cause {
				case ErrNightIdentity, ErrAmbiguousClock, ErrPipelineNight, ErrPackBuild, ErrPackLimit:
					cap = 24 * time.Hour
				}
				want := min(time.Minute*time.Duration(1<<uint(attempt-1)), cap)
				if failure.Reason != cause.Error() || failure.Attempts != attempt || failure.NextRetry.Before(before.Add(want)) || failure.NextRetry.After(time.Now().Add(want)) {
					t.Fatalf("attempt=%d reason=%s delay=%s want=%s", attempt, failure.Reason, failure.NextRetry.Sub(before), want)
				}
			}
		})
	}
}

func TestVerifyFailureDoesNotBlockNextVerifyOrMerge(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	bad := sum([]byte("failing verify job"))
	good := f.sources[0]
	good.Receipt = "invented verification receipt"
	for _, tc := range []struct {
		name    string
		status  int
		want    error
		healthy bool
	}{
		{"temporary", 503, ErrRetry, true}, {"protocol", 400, ErrProtocol, true}, {"authentication", 401, ErrAuth, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.ready, f.started, f.whole = true, false, false
			f.uploaded, f.confirmed = map[string]bool{}, map[string]bool{}
			goodReports, waiting := 0, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				var v struct{ Action, RawHash string }
				json.Unmarshal(body, &v)
				switch v.Action {
				case "verify_jobs":
					json.NewEncoder(w).Encode(map[string]any{"jobs": []Job{{bad, "single"}, {good.Manifest.RawHash, "single"}}, "next": nil})
					return
				case "verify_source":
					if v.RawHash == bad {
						w.WriteHeader(tc.status)
						io.WriteString(w, `{"error":"invented_failure"}`)
						return
					}
					json.NewEncoder(w).Encode(good)
					return
				case "verify_result":
					goodReports++
					json.NewEncoder(w).Encode(map[string]any{"rawHash": good.Manifest.RawHash, "status": "pending", "wholeFile": "verified"})
					return
				}
				if r.URL.Path == workerBase+"waiting" {
					waiting++
				}
				f.serve(w, r)
			}))
			defer srv.Close()
			c := mergeConfig(t, f)
			c.SiteURL = srv.URL
			var out bytes.Buffer
			s, err := Run(context.Background(), c, &out)
			if err != tc.want {
				t.Fatal("wrong run error", err)
			}
			if tc.healthy {
				if s.Merged != 1 || s.Verified != 1 || goodReports != 1 || waiting != 1 || !bytes.Contains(out.Bytes(), []byte(`"verifyFailures"`)) || !bytes.Contains(out.Bytes(), []byte(bad)) {
					t.Fatalf("verification failure blocked independent work: %+v reports=%d waiting=%d", s, goodReports, waiting)
				}
			} else if s.Merged != 0 || s.Verified != 0 || goodReports != 0 || waiting != 0 {
				t.Fatal("fatal auth did not stop run")
			}
		})
	}
}

func TestFailurePruningRequiresCompleteWaitingTraversal(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "failed_page"}[incomplete], func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			gone, live, cursor := sum([]byte("gone")), f.night, sum([]byte("cursor"))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == workerBase+"waiting" {
					if r.URL.Query().Get("after") == "" {
						json.NewEncoder(w).Encode(map[string]any{"nights": []string{}, "next": cursor})
						return
					}
					if incomplete {
						w.WriteHeader(503)
						return
					}
					json.NewEncoder(w).Encode(map[string]any{"nights": []string{live}, "next": nil})
					return
				}
				f.serve(w, r)
			}))
			defer srv.Close()
			c := mergeConfig(t, f)
			c.SiteURL = srv.URL
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{gone, live} {
				if _, err = st.failNight(id, ErrMembership, nil); err != nil {
					t.Fatal(err)
				}
			}
			_, _ = Run(context.Background(), c, io.Discard)
			st, err = openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			_, hasGone := st.failures[gone]
			_, hasLive := st.failures[live]
			if hasGone != incomplete || !hasLive {
				t.Fatalf("incorrect prune: incomplete=%t gone=%t live=%t", incomplete, hasGone, hasLive)
			}
		})
	}
}
