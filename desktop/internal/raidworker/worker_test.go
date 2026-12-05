package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testToken = "fhw_ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopq"

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func zip(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}
func fixtureManifest(raws ...[]byte) (Manifest, [][]byte) {
	m := Manifest{FormatVersion: 1, Logger: "Synthetic Recorder", NightIDs: []string{strings.Repeat("a", 64)}}
	var all bytes.Buffer
	var gz [][]byte
	var hashes []string
	for _, raw := range raws {
		b := zip(raw)
		gz = append(gz, b)
		m.Parts = append(m.Parts, RawPart{Object: Object{SHA256: sum(b), Bytes: int64(len(b))}, RawSHA256: sum(raw), RawBytes: int64(len(raw))})
		all.Write(raw)
		hashes = append(hashes, sum(raw))
	}
	m.PartCount = len(m.Parts)
	m.RawBytes = int64(all.Len())
	m.RawHash = sum(all.Bytes())
	m.PartsDigest = sum([]byte(strings.Join(hashes, "\n")))
	return m, gz
}
func configFor(t *testing.T, url string) Config {
	t.Helper()
	d := t.TempDir()
	token := filepath.Join(d, "token")
	if err := os.WriteFile(token, []byte(testToken+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return Config{SiteURL: url, TokenFile: token, StateDir: filepath.Join(d, "state"), Budget: time.Minute, RequestTimeout: time.Second * 10, MaxJobs: 10}
}

func TestVerifyOnlyObservedMatchAndMismatch(t *testing.T) {
	for _, bad := range []bool{false, true} {
		t.Run(map[bool]string{false: "match", true: "mismatch"}[bad], func(t *testing.T) {
			m, parts := fixtureManifest([]byte("first\n"), []byte("second\n"))
			actual := m.RawHash
			if bad {
				m.RawHash = strings.Repeat("b", 64)
			}
			var mu sync.Mutex
			verifying := true
			reports := 0
			downloads := 0
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/part/") {
					if r.Header.Get("Authorization") != "" {
						t.Error("token on Storage")
					}
					mu.Lock()
					downloads++
					mu.Unlock()
					i := 0
					if strings.HasSuffix(r.URL.Path, "1") {
						i = 1
					}
					w.Write(parts[i])
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+testToken {
					t.Error("missing bearer")
				}
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/ping") {
					io.WriteString(w, `{"ok":true}`)
					return
				}
				if strings.HasSuffix(r.URL.Path, "/waiting") {
					io.WriteString(w, `{"nights":[],"next":null}`)
					return
				}
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				switch body["action"] {
				case "verify_jobs":
					mu.Lock()
					v := verifying
					mu.Unlock()
					jobs := []any{}
					if v {
						jobs = append(jobs, map[string]any{"rawHash": m.RawHash, "source": "single"})
					}
					json.NewEncoder(w).Encode(map[string]any{"jobs": jobs, "next": nil})
				case "verify_source":
					ds := []Download{}
					for i, p := range m.Parts {
						ds = append(ds, Download{Object: p.Object, Path: "immutable", SignedURL: srv.URL + "/part/" + string(rune('0'+i))})
					}
					json.NewEncoder(w).Encode(Source{Manifest: m, Parts: ds, Receipt: "opaque-receipt"})
				case "verify_result":
					if body["observedRawHash"] != actual || body["observedRawBytes"] != float64(13) {
						t.Errorf("not actual observations: %v", body)
					}
					mu.Lock()
					reports++
					verifying = false
					mu.Unlock()
					if bad {
						w.WriteHeader(409)
						io.WriteString(w, `{"error":"raw_hash_mismatch"}`)
					} else {
						json.NewEncoder(w).Encode(map[string]any{"rawHash": m.RawHash, "status": "pending", "wholeFile": "verified"})
					}
				default:
					t.Error("unexpected action")
					w.WriteHeader(400)
				}
			}))
			defer srv.Close()
			var logs bytes.Buffer
			summary, err := Run(context.Background(), configFor(t, srv.URL), &logs)
			if err != nil {
				t.Fatal(err)
			}
			if reports != 1 || downloads != 2 {
				t.Fatalf("reports=%d downloads=%d", reports, downloads)
			}
			if bad && summary.Mismatched != 1 || !bad && summary.Verified != 1 {
				t.Fatalf("summary=%+v", summary)
			}
			if strings.Contains(logs.String(), testToken) || strings.Contains(logs.String(), "opaque-receipt") {
				t.Fatal("credential in logs")
			}
		})
	}
}
func TestDryRunMakesNoRequests(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer s.Close()
	c := configFor(t, s.URL)
	c.DryRun = true
	var out bytes.Buffer
	if _, err := Run(context.Background(), c, &out); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	if !strings.Contains(out.String(), "dry_run") {
		t.Fatal(out.String())
	}
}
