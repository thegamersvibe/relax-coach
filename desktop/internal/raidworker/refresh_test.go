package raidworker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyRefreshesRemainingURLsWithoutCrossingAttempts(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(map[bool]string{false: "refresh", true: "replaced"}[change], func(t *testing.T) {
			m, z := fixtureManifest([]byte("one\n"), []byte("two\n"))
			gets, reports := 0, 0
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/p/") {
					if r.URL.Path == "/p/1" && gets < 2 {
						w.WriteHeader(403)
						return
					}
					i := 0
					if r.URL.Path == "/p/1" {
						i = 1
					}
					w.Write(z[i])
					return
				}
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				if body["action"] == "verify_source" {
					gets++
					paths := []string{"key-0", "key-1"}
					if change && gets > 1 {
						paths[1] = "new-attempt"
					}
					parts := []Download{}
					for i, p := range m.Parts {
						parts = append(parts, Download{Object: p.Object, Path: paths[i], SignedURL: srv.URL + "/p/" + string(rune('0'+i))})
					}
					json.NewEncoder(w).Encode(Source{Manifest: m, Parts: parts, Receipt: "opaque"})
				} else {
					reports++
					json.NewEncoder(w).Encode(map[string]any{"rawHash": m.RawHash, "status": "pending", "wholeFile": "verified"})
				}
			}))
			defer srv.Close()
			_, e := newClient(configFor(t, srv.URL), testToken).verify(context.Background(), Job{m.RawHash, "single"})
			if change {
				if e != ErrChanged || reports != 0 {
					t.Fatalf("crossed attempt: %v reports=%d", e, reports)
				}
			} else if e != nil || reports != 1 || gets < 2 {
				t.Fatalf("failed refresh: %v reports=%d gets=%d", e, reports, gets)
			}
		})
	}
}
