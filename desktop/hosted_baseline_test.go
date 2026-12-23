package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

const hostedTestToken = "synthetic-hosted-device-secret"

func hostedFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("raidrules", "testdata", "forever-snapshot-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func hostedTag(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// hostedSite is a synthetic site: it counts hits and records If-None-Match.
type hostedSite struct {
	*httptest.Server
	hits    atomic.Int32
	mu      sync.Mutex
	matches []string
	tokens  []string
	handler func(w http.ResponseWriter, r *http.Request)
}

func (s *hostedSite) seen() (matches, tokens []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.matches...), append([]string(nil), s.tokens...)
}

func newHostedSite(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *hostedSite {
	t.Helper()
	s := &hostedSite{handler: handler}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		s.matches = append(s.matches, r.Header.Get("If-None-Match"))
		s.tokens = append(s.tokens, r.Header.Get("Authorization"))
		s.mu.Unlock()
		s.handler(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func serveSnapshot(body []byte, tag string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if tag != "" {
			w.Header().Set("ETag", tag)
		}
		if r.Header.Get("If-None-Match") == tag && tag != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
}

// hostedClient is the app's real device-linked client; linked writes the link file first.
func hostedClient(t *testing.T, base string, linked bool) *upload.Client {
	t.Helper()
	dir := t.TempDir()
	if linked {
		if err := os.WriteFile(filepath.Join(dir, "device-token"), []byte(hostedTestToken), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := upload.NewClient(base, dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Linked() != linked {
		t.Fatalf("linked=%v", c.Linked())
	}
	return c
}

// unhurried is a linked client whose fetches ignore the refresh's deadline,
// so a test about what an answer does waits for the answer itself instead of
// racing a wall-clock budget against machine load (a slow CI runner
// otherwise turns the answer into a timeout). The deadline's own behaviour is
// TestHostedBaselineOfflineAndHangingSiteUseTheCache's job, with a real client.
type unhurried struct{ *upload.Client }

func (u unhurried) FetchBaseline(ctx context.Context, etag string) (upload.BaselineReply, error) {
	return u.Client.FetchBaseline(context.WithoutCancel(ctx), etag)
}

func (u unhurried) FetchRaidRules(ctx context.Context, etag string) (upload.RaidRulesReply, error) {
	return u.Client.FetchRaidRules(context.WithoutCancel(ctx), etag)
}

// captureLog collects every log line written during the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(out); log.SetFlags(flags) })
	return &buf
}

func assertNoSecrets(t *testing.T, base string, texts ...string) {
	t.Helper()
	host := strings.TrimPrefix(base, "http://")
	for _, text := range texts {
		for _, secret := range []string{hostedTestToken, "Bearer", base, host, "/api/companion"} {
			if strings.Contains(text, secret) {
				t.Fatalf("log or status line holds %q: %q", secret, text)
			}
		}
	}
}

func goodCache(t *testing.T) (string, []byte) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	b := hostedFixture(t)
	if _, err := raidrules.StoreHosted(dir, b); err != nil {
		t.Fatal(err)
	}
	return dir, b
}

func cacheBytes(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "baseline-forever.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHostedBaselineTimeoutIsFiveSeconds(t *testing.T) {
	if hostedBaselineTimeout != 5*time.Second {
		t.Fatalf("start-up fetch timeout %v", hostedBaselineTimeout)
	}
}

func TestHostedBaselineValidDownloadIsCachedThenConditional(t *testing.T) {
	logs := captureLog(t)
	b := hostedFixture(t)
	site := newHostedSite(t, serveSnapshot(b, hostedTag(b)))
	c := hostedClient(t, site.URL, true)
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	if status := refreshHostedBaseline(context.Background(), c, dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if !bytes.Equal(cacheBytes(t, dir), b) || raidrules.HostedETag(dir) != hostedTag(b) {
		t.Fatal("valid download not cached")
	}
	if status := refreshHostedBaseline(context.Background(), c, dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	matches, tokens := site.seen()
	if site.hits.Load() != 2 || matches[0] != "" || matches[1] != hostedTag(b) || tokens[0] != "Bearer "+hostedTestToken {
		t.Fatalf("requests %d, If-None-Match %q", site.hits.Load(), matches)
	}
	assertNoSecrets(t, site.URL, logs.String())
}

func TestHostedBaselineNotModifiedKeepsTheCache(t *testing.T) {
	dir, b := goodCache(t)
	site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", hostedTag(b))
		w.WriteHeader(http.StatusNotModified)
	})
	before, _ := os.Stat(filepath.Join(dir, "baseline-forever.json"))
	if status := refreshHostedBaseline(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	after, _ := os.Stat(filepath.Join(dir, "baseline-forever.json"))
	matches, _ := site.seen()
	if len(matches) != 1 || matches[0] != hostedTag(b) || !os.SameFile(before, after) || !bytes.Equal(cacheBytes(t, dir), b) {
		t.Fatalf("If-None-Match %q; cache rewritten", matches)
	}
}

func TestHostedBaselineInvalidDownloadRefusedWithOneStatusLine(t *testing.T) {
	logs := captureLog(t)
	dir, good := goodCache(t)
	bad := bytes.Replace(good, []byte(`"2026-12-01.1"`), []byte(`"2026-12-08.1"`), 1)
	bad = bytes.Replace(bad, []byte(`"schema": 1,`), []byte(`"schema": 1, "min_entries": 1,`), 1)
	site := newHostedSite(t, serveSnapshot(bad, hostedTag(bad)))
	status := refreshHostedBaseline(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget)
	if status != "baseline 2026-12-08.1 refused" {
		t.Fatalf("status %q", status)
	}
	if !bytes.Equal(cacheBytes(t, dir), good) || raidrules.HostedETag(dir) != hostedTag(good) {
		t.Fatal("an invalid download replaced the good cache")
	}
	if n := strings.Count(logs.String(), "refused"); n != 1 {
		t.Fatalf("%d refusal lines: %q", n, logs.String())
	}
	assertNoSecrets(t, site.URL, logs.String(), status)
	// The status line is shown where start-up upload problems already appear.
	bridge := newNativeBridge(&App{}, true, nativeServices{baselineStatus: func() string { return status }})
	defer bridge.Close()
	if got := bridge.uploadStatus().LinkMessage; got != status {
		t.Fatalf("Settings line %q", got)
	}
	quiet := newNativeBridge(&App{}, true, nativeServices{baselineStatus: func() string { return "" }})
	defer quiet.Close()
	if got := quiet.uploadStatus().LinkMessage; got != "" {
		t.Fatalf("line without a refusal: %q", got)
	}
}

func TestHostedBaselineRefusedTransportBodiesKeepTheCache(t *testing.T) {
	logs := captureLog(t)
	for _, tc := range []struct {
		name, status string
		body         func(good []byte) ([]byte, string)
	}{
		{"oversize", "baseline (unknown version) refused", func(good []byte) ([]byte, string) {
			big := append(append([]byte(nil), good...), bytes.Repeat([]byte(" "), upload.BaselineMaxBytes)...)
			return big, hostedTag(big)
		}},
		{"tag is not the body hash", "baseline (unknown version) refused", func(good []byte) ([]byte, string) {
			next := bytes.Replace(good, []byte(`"2026-12-01.1"`), []byte(`"2026-12-01.2"`), 1)
			return next, hostedTag(good)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, good := goodCache(t)
			body, tag := tc.body(good)
			site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("ETag", tag)
				_, _ = w.Write(body)
			})
			status := refreshHostedBaseline(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget)
			if status != tc.status || !bytes.Equal(cacheBytes(t, dir), good) {
				t.Fatalf("status %q; cache kept=%v", status, bytes.Equal(cacheBytes(t, dir), good))
			}
			assertNoSecrets(t, site.URL, logs.String(), status)
		})
	}
}

func TestHostedBaselineQuietOutcomesKeepTheCache(t *testing.T) {
	logs := captureLog(t)
	for _, tc := range []struct {
		name    string
		handler func(w http.ResponseWriter, r *http.Request)
	}{
		{"no_baseline", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no_baseline"}`))
		}},
		{"server error", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"server_error"}`))
		}},
		{"blocked member", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"blocked"}`))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, good := goodCache(t)
			site := newHostedSite(t, tc.handler)
			status := refreshHostedBaseline(context.Background(), unhurried{hostedClient(t, site.URL, true)}, dir, hostedTestBudget)
			if status != "" || !bytes.Equal(cacheBytes(t, dir), good) || site.hits.Load() != 1 {
				t.Fatalf("status %q, hits %d", status, site.hits.Load())
			}
			assertNoSecrets(t, site.URL, logs.String())
		})
	}
	if !strings.Contains(logs.String(), "no_baseline") {
		t.Fatalf("no diagnostic line: %q", logs.String())
	}
}

// A 401 on the baseline read is a refusal like any other: the cache stays, the
// app stays linked, nothing is retried, and there is no status line.
func TestHostedBaselineAuthRefusalKeepsTheLinkAndTheCache(t *testing.T) {
	logs := captureLog(t)
	for _, code := range []string{"unauthorized", "revoked"} {
		t.Run(code, func(t *testing.T) {
			dir, good := goodCache(t)
			site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"` + code + `"}`))
			})
			client := hostedClient(t, site.URL, true)
			status := refreshHostedBaseline(context.Background(), client, dir, hostedTestBudget)
			if !client.Linked() {
				t.Fatal("a 401 on the baseline read unlinked the app")
			}
			if status != "" || !bytes.Equal(cacheBytes(t, dir), good) || site.hits.Load() != 1 {
				t.Fatalf("status %q, hits %d, cache kept=%v", status, site.hits.Load(), bytes.Equal(cacheBytes(t, dir), good))
			}
			assertNoSecrets(t, site.URL, logs.String())
		})
	}
	if !strings.Contains(logs.String(), "unauthorized") || !strings.Contains(logs.String(), "revoked") {
		t.Fatalf("no diagnostic line: %q", logs.String())
	}
}

func TestHostedBaselineOfflineAndHangingSiteUseTheCache(t *testing.T) {
	logs := captureLog(t)
	dir, good := goodCache(t)
	offline := newHostedSite(t, serveSnapshot(good, hostedTag(good)))
	base := offline.URL
	c := hostedClient(t, base, true)
	offline.Close()
	if status := refreshHostedBaseline(context.Background(), c, dir, hostedTestBudget); status != "" || !bytes.Equal(cacheBytes(t, dir), good) {
		t.Fatalf("offline: %q", status)
	}
	assertNoSecrets(t, base, logs.String())

	release := make(chan struct{})
	hanging := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) }) // runs before the server closes
	limit := 300 * time.Millisecond
	before := logs.Len()
	start := time.Now()
	status := refreshHostedBaseline(context.Background(), hostedClient(t, hanging.URL, true), dir, limit)
	if took := time.Since(start); took > limit+2*time.Second {
		t.Fatalf("start-up waited %v past a %v limit", took, limit)
	}
	// One request at most: under load (-race) the limit can pass before the
	// request reaches the site, so 0 hits is not a failure; a retry is. The
	// timeout line shows the request was made and ran into the limit.
	if hits := hanging.hits.Load(); status != "" || !bytes.Equal(cacheBytes(t, dir), good) || hits > 1 {
		t.Fatalf("hanging: %q, hits %d", status, hits)
	}
	if got := logs.String()[before:]; !strings.Contains(got, "hosted baseline: kept the cached copy (timeout)") {
		t.Fatalf("hanging: no timeout line: %q", got)
	}
	assertNoSecrets(t, hanging.URL, logs.String())
}

func TestHostedBaselineNotLinkedMakesNoRequest(t *testing.T) {
	logs := captureLog(t)
	dir, good := goodCache(t)
	site := newHostedSite(t, serveSnapshot(good, hostedTag(good)))
	if status := refreshHostedBaseline(context.Background(), hostedClient(t, site.URL, false), dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if site.hits.Load() != 0 {
		t.Fatalf("an unlinked app sent %d requests", site.hits.Load())
	}
	if logs.Len() != 0 {
		t.Fatalf("an unlinked app has nothing to report: %q", logs.String())
	}
}

func TestHostedBaselineRunsBeforeRaidRulesLoad(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	fetch := strings.Index(text, "refreshHostedBaselineAtStart()")
	rules := strings.Index(text, "_, _ = raidConfig()")
	if fetch < 0 || rules < 0 || fetch > rules {
		t.Fatal("the hosted baseline must be fetched before raid rules load")
	}
	nat, err := os.ReadFile("native_raid_upload.go")
	if err != nil || !strings.Contains(string(nat), "defaultGuildClient()") {
		t.Fatal("uploads must share the start-up device-link client")
	}
}

// An edge that weakens the tag (W/"<sha256>") on the same bytes does not stop the
// feature: the download is kept, the cache tag is the strong form, and the next
// start sends that and gets a 304 that keeps the cache.
func TestHostedBaselineWeakTagDownloadIsCachedThenConditional(t *testing.T) {
	logs := captureLog(t)
	b := hostedFixture(t)
	strong := hostedTag(b)
	site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("ETag", "W/"+strong)
		if inm := r.Header.Get("If-None-Match"); inm == strong || inm == "W/"+strong {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	})
	c := hostedClient(t, site.URL, true)
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	if status := refreshHostedBaseline(context.Background(), c, dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if !bytes.Equal(cacheBytes(t, dir), b) || raidrules.HostedETag(dir) != strong {
		t.Fatal("weak-tagged download not cached under the strong tag")
	}
	before, _ := os.Stat(filepath.Join(dir, "baseline-forever.json"))
	if status := refreshHostedBaseline(context.Background(), c, dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	after, _ := os.Stat(filepath.Join(dir, "baseline-forever.json"))
	matches, _ := site.seen()
	if len(matches) != 2 || matches[0] != "" || matches[1] != strong || !os.SameFile(before, after) {
		t.Fatalf("If-None-Match %q; cache rewritten=%v", matches, !os.SameFile(before, after))
	}
	assertNoSecrets(t, site.URL, logs.String())
}
