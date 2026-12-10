package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// exactConflictSite is TestExistingExactBytesConflictIsNoop's exact-hash
// fixture: source 0 already holds the night's exact output bytes under other
// gzip descriptors, and every start answers 409 upload_conflict. finish, when
// set, answers the site's finish replies; it returns false to leave a request
// to the fake site.
type exactConflictSite struct {
	f                  *fakeSite
	srv                *httptest.Server
	original           Manifest
	conflicts          int
	finishRequests     int
	readsAfterConflict int
}

func newExactConflictSite(t *testing.T, finish func(w http.ResponseWriter, hash string) bool) *exactConflictSite {
	t.Helper()
	raw := syntheticNightSegment(t, withNextSession(t, syntheticLog(t, true, false)))
	f := newFakeSite(t, raw, syntheticLog(t, false, false))
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	z.Comment = "independent synthetic producer"
	if _, err := z.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.blobs["/source/0"] = compressed.Bytes()
	object := Object{SHA256: sum(compressed.Bytes()), Bytes: int64(compressed.Len())}
	f.sources[0].Manifest.Parts[0].Object, f.sources[0].Parts[0].Object = object, object
	x := &exactConflictSite{f: f, original: f.sources[0].Manifest}
	x.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action  string `json:"action"`
			RawHash string `json:"rawHash"`
		}
		_ = json.Unmarshal(b, &control)
		if r.URL.Path == workerBase+"upload" {
			switch control.Action {
			case "start":
				x.conflicts++
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
				return
			case "finish":
				x.finishRequests++
				if finish != nil && finish(w, control.RawHash) {
					return
				}
			}
		}
		if r.URL.Path == workerBase+"originals" && x.conflicts > 0 {
			x.readsAfterConflict++
		}
		f.serve(w, r)
	}))
	t.Cleanup(x.srv.Close)
	return x
}

func failedWith(s Summary, night string, reason error) bool {
	for _, failure := range s.Failures {
		if failure.NightID == night && failure.Reason == reason.Error() {
			return true
		}
	}
	return false
}

// PR #144 review r2, point 1, in the reviewer's scenario: the officers saved
// rules (hosted revision 7), so the worker's pipeline pack for this night
// differs from the pack of the complete original holding the same raw bytes.
// The site holds no worker row for the hash, so finish answers not_found.
// That proves nothing about which pack is published: the night must not be
// counted merged on any run, its journal entry must survive the next run's
// reconciliation (which otherwise retires not_found entries), and the night
// keeps failing with upload_conflict.
func TestExactBytesConflictUnderSavedRulesStaysPending(t *testing.T) {
	x := newExactConflictSite(t, nil) // finish: the fake site's 404 not_found
	f := x.f
	f.scoreConfig = fixtureConfig(t)
	c := pipelineMergeConfig(t, f)
	c.SiteURL = x.srv.URL
	hash := x.original.RawHash
	sources := append([]Source{}, f.sources...)
	for attempt := 1; attempt <= 2; attempt++ {
		s, err := Run(context.Background(), c, io.Discard)
		st, stateErr := openState(c.StateDir)
		if stateErr != nil {
			t.Fatal(stateErr)
		}
		if s.ScoreConfig == nil || s.ScoreConfig.Rules != "hosted:7" || x.conflicts != attempt {
			t.Fatalf("attempt %d fixture: the saved rules must build the pack and meet the conflict once per run: note=%+v conflicts=%d err=%v", attempt, s.ScoreConfig, x.conflicts, err)
		}
		if s.Merged != 0 || err == nil {
			t.Fatalf("attempt %d counted an unpublished night as merged: %+v err=%v finishRequests=%d", attempt, s, err, x.finishRequests)
		}
		entry, ok := st.pending[hash]
		if !ok || entry.NightID != f.night || entry.Runs != attempt-1 || len(s.Retired) != 0 {
			t.Fatalf("attempt %d lost the publication intent: pending=%v retired=%v", attempt, st.pending, s.Retired)
		}
		if !failedWith(s, f.night, errUploadConflict) || len(s.Pending) != 1 || s.Pending[0].RawHash != hash {
			t.Fatalf("attempt %d does not report the conflict: failures=%+v pending=%+v", attempt, s.Failures, s.Pending)
		}
		if f.starts != 0 || f.puts != 0 || f.finishes != 0 || !reflect.DeepEqual(f.sources, sources) {
			t.Fatalf("attempt %d changed the site: starts=%d puts=%d finishes=%d", attempt, f.starts, f.puts, f.finishes)
		}
	}
}

// Control: after the 409, finish answers complete for this hash (the worker's
// own row finished), which is the one proof that settles the night.
func TestExactBytesConflictFinishCompleteSettles(t *testing.T) {
	x := newExactConflictSite(t, func(w http.ResponseWriter, hash string) bool {
		_, _ = io.WriteString(w, `{"rawHash":"`+hash+`","status":"complete"}`)
		return true
	})
	c := mergeConfig(t, x.f)
	c.SiteURL = x.srv.URL
	s, err := Run(context.Background(), c, io.Discard)
	st, stateErr := openState(c.StateDir)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	if err != nil || s.Merged != 1 || len(st.pending) != 0 || len(st.failures) != 0 || x.finishRequests != 1 {
		t.Fatalf("finish complete did not settle the conflict: %+v err=%v finishRequests=%d", s, err, x.finishRequests)
	}
	if x.conflicts != 1 || x.f.starts != 0 || x.f.puts != 0 || !reflect.DeepEqual(x.original, x.f.sources[0].Manifest) {
		t.Fatal("collision changed the existing representation")
	}
}
