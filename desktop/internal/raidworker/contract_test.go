package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestVerifyRequiresPublicWholeFileAcknowledgement(t *testing.T) {
	for _, kind := range []string{"valid", "missing_wholeFile", "wrong_identity", "not_pending", "database_only"} {
		t.Run(kind, func(t *testing.T) {
			m, blobs := fixtureManifest([]byte("proof bytes\n"))
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/part" {
					_, _ = w.Write(blobs[0])
					return
				}
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["action"] == "verify_source" {
					_ = json.NewEncoder(w).Encode(Source{Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/part", SignedURL: srv.URL + "/part"}}, Receipt: "proof-attempt"})
					return
				}
				response := map[string]any{"rawHash": m.RawHash, "status": "pending", "wholeFile": "verified"}
				switch kind {
				case "missing_wholeFile":
					delete(response, "wholeFile")
				case "wrong_identity":
					response["rawHash"] = strings.Repeat("f", 64)
				case "not_pending":
					response["status"] = "verifying"
				case "database_only":
					delete(response, "wholeFile")
					response["whole_verified"] = true
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer srv.Close()
			_, err := newClient(configFor(t, srv.URL), testToken).verify(context.Background(), Job{m.RawHash, "single"})
			if kind == "valid" && err != nil || kind != "valid" && err != ErrProtocol {
				t.Fatalf("proof acknowledgement %s: %v", kind, err)
			}
		})
	}
}

func TestFinishRequiresMatchingPublicIdentity(t *testing.T) {
	for _, kind := range []string{"valid", "missing_hash", "wrong_hash", "dropped"} {
		t.Run(kind, func(t *testing.T) {
			hash := sum([]byte("merged bytes"))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if len(body) != 2 || body["action"] != "finish" || body["rawHash"] != hash {
					t.Errorf("finish leaked internal proof fields: %v", body)
				}
				response := map[string]any{"rawHash": hash, "status": "complete", "confirmed": []int{0, 1}}
				switch kind {
				case "missing_hash":
					delete(response, "rawHash")
				case "wrong_hash":
					response["rawHash"] = strings.Repeat("f", 64)
				case "dropped":
					response["status"] = "dropped"
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer srv.Close()
			err := newClient(configFor(t, srv.URL), testToken).finish(context.Background(), hash)
			if kind == "valid" && err != nil || kind != "valid" && err != ErrProtocol {
				t.Fatalf("finish %s: %v", kind, err)
			}
		})
	}
}

func TestWaitingFollowsEmptyCandidatePageAndRestarts(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	// 100 settled candidates precede the ready night. The cursor is not a
	// ready-night identity; after null, the next invocation starts from scratch.
	for i := 1; i <= 100; i++ {
		f.candidates = append(f.candidates, fmt.Sprintf("%064x", i))
	}
	f.candidates = append(f.candidates, f.night)
	c := mergeConfig(t, f)
	for run := 0; run < 2; run++ {
		s, err := Run(context.Background(), c, io.Discard)
		if err != nil || s.Merged != 1-run {
			t.Fatalf("run %d: %+v %v", run, s, err)
		}
	}
	want := []string{"", f.candidates[99], "", f.candidates[99]}
	if !reflect.DeepEqual(f.waitingAfter, want) || f.finishes != 1 {
		t.Fatalf("after=%v finishes=%d", f.waitingAfter, f.finishes)
	}
}

func TestMergeExactly201Sources(t *testing.T) {
	raws := [][]byte{syntheticLog(t, true, false)}
	thin := syntheticLog(t, false, false)
	for i := 0; i < 200; i++ {
		raws = append(raws, append(append([]byte{}, thin...), []byte(fmt.Sprintf("synthetic ignored row %d\n", i))...))
	}
	f := newFakeSite(t, raws...)
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = []string{sum([]byte("old root one")), sum([]byte("old root two"))}
	c := mergeConfig(t, f)
	// Parsing all 201 sources under -race and CPU contention can exceed the
	// shared helper's one-minute budget. This tests cardinality, not throughput.
	c.Budget = 3 * time.Minute
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 || f.finishes != 1 || len(f.reports) != 201 || len(f.coverage) != 202 {
		t.Fatalf("201-source merge: %+v %v starts=%d finishes=%d reports=%d coverage=%d", s, err, f.starts, f.finishes, len(f.reports), len(f.coverage))
	}
}

func TestSourcesRejectOverflowWithoutTruncation(t *testing.T) {
	m, _ := fixtureManifest([]byte("synthetic bytes"))
	all := []Source{}
	for i := 1; i <= 202; i++ {
		copy := m
		copy.RawHash = fmt.Sprintf("%064x", i)
		all = append(all, Source{Role: "input", Coverage: []string{copy.RawHash}, Manifest: copy})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(originals{Sources: all, Receipt: "over-cap"})
	}))
	defer srv.Close()
	_, err := newClient(configFor(t, srv.URL), testToken).sources(context.Background(), m.NightIDs[0])
	if err != ErrProtocol {
		t.Fatalf("overflow accepted or truncated: %v", err)
	}
}

func TestSourceLimitSkipsNightWithoutRetryOrPublication(t *testing.T) {
	for _, at := range []string{"sources", "start"} {
		t.Run(at, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			f.sourceLimitAt = at
			c := mergeConfig(t, f)
			var out bytes.Buffer
			s, err := Run(context.Background(), c, &out)
			if err != nil || s.Merged != 0 || s.Deferred != 0 || f.limitReplies != 1 || f.starts != 0 || f.puts != 0 || f.finishes != 0 || !strings.Contains(out.String(), `"source_limit":1`) {
				t.Fatalf("terminal skip: %+v %v replies=%d starts=%d puts=%d finishes=%d log=%s", s, err, f.limitReplies, f.starts, f.puts, f.finishes, out.String())
			}
			st, err := openState(c.StateDir)
			if err != nil || len(st.pending) != 0 {
				t.Fatalf("terminal refusal journaled for retry: %v %+v", err, st)
			}
			if _, err = Run(context.Background(), c, io.Discard); err != nil || f.limitReplies != 1 {
				t.Fatalf("refused night retried: %v replies=%d", err, f.limitReplies)
			}
		})
	}
}

func TestSourceLimitContinuesToNextNight(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	bad := strings.Repeat("0", 63) + "1"
	var skipped int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/waiting") {
			_ = json.NewEncoder(w).Encode(map[string]any{"nights": []string{bad, f.night}, "next": nil})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/originals") {
			b, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(b))
			var request struct {
				NightID string `json:"nightId"`
			}
			_ = json.Unmarshal(b, &request)
			if request.NightID == bad {
				skipped++
				w.WriteHeader(409)
				_, _ = io.WriteString(w, `{"error":"source_limit"}`)
				return
			}
		}
		f.serve(w, r)
	}))
	defer srv.Close()
	c := mergeConfig(t, f)
	c.SiteURL = srv.URL
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || skipped != 1 || f.finishes != 1 {
		t.Fatalf("skip blocked successor: %+v %v skips=%d finishes=%d", s, err, skipped, f.finishes)
	}
}
