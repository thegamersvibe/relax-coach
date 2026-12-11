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

func TestExistingExactBytesConflictIsNoop(t *testing.T) {
	for _, tc := range []struct {
		name   string
		exact  bool
		status int
	}{
		// A complete original holds these exact bytes, and finish answers
		// not_found (fakeSite: no worker row for the hash): the app's
		// version of the night stays. The entry retires as app_version_kept
		// in this run (conflict_proof_test.go), not counted merged.
		{"exact_hash_not_found_keeps_app_version", true, 409},
		// The originals read after the 409 holds no complete original with
		// this hash, so finish is not asked and the night stays pending.
		{"different_hash_stays_pending", false, 409},
		{"wrong_status", true, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := withNextSession(t, syntheticLog(t, true, false))
			if tc.exact {
				raw = syntheticNightSegment(t, raw)
			}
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
			original := f.sources[0].Manifest
			conflicts, readsAfterConflict, finishRequests := 0, 0, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(b))
				var control struct {
					Action   string
					Manifest Manifest
				}
				json.Unmarshal(b, &control)
				if control.Action == "start" {
					if tc.exact && reflect.DeepEqual(control.Manifest.Parts, original.Parts) {
						t.Error("fixture must have different gzip descriptors")
					}
					conflicts++
					w.WriteHeader(tc.status)
					io.WriteString(w, `{"error":"upload_conflict"}`)
					return
				}
				if control.Action == "finish" {
					finishRequests++
				}
				if r.URL.Path == workerBase+"originals" && conflicts > 0 {
					readsAfterConflict++
				}
				f.serve(w, r)
			}))
			defer srv.Close()
			c := mergeConfig(t, f)
			c.SiteURL = srv.URL
			s, err := Run(context.Background(), c, io.Discard)
			st, stateErr := openState(c.StateDir)
			if stateErr != nil {
				t.Fatal(stateErr)
			}
			kept := tc.exact && tc.status == 409
			if kept {
				if err != nil || s.Merged != 0 || len(st.pending) != 0 || !retiredWith(s, original.RawHash, appVersionKept) || readsAfterConflict != 1 {
					t.Fatalf("app version not kept: %+v err=%v pending=%v reads=%d", s, err, st.pending, readsAfterConflict)
				}
			} else if err == nil || s.Merged != 0 || len(st.pending) != 1 {
				t.Fatalf("unproved conflict cleared publication intent: %+v %v", s, err)
			}
			if tc.status == 409 && !kept {
				if !failedWith(s, f.night, errUploadConflict) || readsAfterConflict != 1 {
					t.Fatalf("conflict not reported as upload_conflict: %+v reads=%d", s.Failures, readsAfterConflict)
				}
			}
			if want := map[bool]int{true: 1}[tc.exact && tc.status == 409]; finishRequests != want {
				t.Fatalf("finish requests = %d, want %d", finishRequests, want)
			}
			if conflicts != 1 || f.starts != 0 || f.puts != 0 || f.finishes != 0 || !reflect.DeepEqual(original, f.sources[0].Manifest) {
				t.Fatal("collision changed the existing representation")
			}
		})
	}
}
