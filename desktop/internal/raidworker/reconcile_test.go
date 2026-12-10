package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReconciledFailureSurvivesVerificationBudgetExit(t *testing.T) {
	hash, night := strings.Repeat("b", 64), strings.Repeat("c", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == workerBase+"ping" {
			io.WriteString(w, `{"ok":true}`)
			return
		}
		if r.URL.Path == workerBase+"originals" {
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"sources_changed"}`)
			return
		}
		var control struct{ Action string }
		json.NewDecoder(r.Body).Decode(&control)
		if control.Action == "verify_jobs" {
			json.NewEncoder(w).Encode(map[string]any{"jobs": []Job{{hash, "single"}}, "next": nil})
			return
		}
		if control.Action == "finish" {
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"parts_pending"}`)
			return
		}
		t.Errorf("unexpected request: %s", control.Action)
		w.WriteHeader(500)
	}))
	defer srv.Close()
	c := configFor(t, srv.URL)
	c.MaxJobs, c.RulesDir = 1, "../../../rules/raid"
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: night, Engine: Version, Config: builtInConfig} // this build's own entry
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if err != ErrChanged || len(s.Failures) != 1 {
		t.Fatalf("budget hid failed reconciliation: %+v %v", s, err)
	}
}

func TestJournalOnlyRetiresAuthoritativeRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		retire bool
	}{
		{"unknown", 404, `{"error":"not_found"}`, true},
		{"terminal_mismatch", 400, `{"error":"raw_hash_mismatch"}`, true},
		{"changed", 409, `{"error":"sources_changed"}`, true},
		{"foreign_404", 404, `not a site reply`, false},
		{"backend_not_found", 503, `{"error":"not_found"}`, false},
		{"backend_mismatch", 503, `{"error":"raw_hash_mismatch"}`, false},
		{"backend_changed", 503, `{"error":"sources_changed"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			hash := strings.Repeat("a", 64)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(b))
				var control struct{ RawHash string }
				json.Unmarshal(b, &control)
				if control.RawHash == hash {
					w.WriteHeader(tc.status)
					io.WriteString(w, tc.body)
					return
				}
				f.serve(w, r)
			}))
			defer srv.Close()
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
			var out bytes.Buffer
			s, err := Run(context.Background(), c, &out)
			if s.Merged != 1 || (tc.retire && err != nil) || (!tc.retire && err != ErrRetry) {
				t.Fatalf("reconciliation: %+v %v", s, err)
			}
			st, err = openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			_, retained := st.pending[hash]
			if retained == tc.retire {
				t.Fatalf("retained=%v want=%v", retained, !tc.retire)
			}
			if tc.retire && !strings.Contains(out.String(), hash) {
				t.Fatal("retired allocation not reported")
			}
		})
	}
}
