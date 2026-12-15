package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic bytes: the transport never interprets the document, only its size and tag.
var rulesBody = []byte(`{"schema":1,"revision":7,"synthetic":true}`)

func TestRaidRulesNotLinkedMakesNoRequest(t *testing.T) {
	var hits atomic.Int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		serveBaseline(w, rulesBody, baselineTag(rulesBody))
	})
	got, err := c.FetchRaidRules(context.Background(), "")
	if !errors.Is(err, ErrRaidRulesNotLinked) || got.Body != nil || got.NotModified || got.NoRules {
		t.Fatalf("unlinked fetch: %+v, %v", got, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("unlinked app sent %d requests", hits.Load())
	}
}

func TestRaidRulesDownloadUsesDeviceLink(t *testing.T) {
	var hits atomic.Int32
	var base string
	var encodings []string
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/companion/raid-rules" || r.URL.RawQuery != "" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken || r.Header.Get("Origin") != base {
			t.Error("device link or origin missing")
		}
		if _, ok := r.Header["If-None-Match"]; ok {
			t.Error("If-None-Match sent without a cached tag")
		}
		encodings = append(encodings, strings.Join(r.Header.Values("Accept-Encoding"), "|"))
		serveBaseline(w, rulesBody, baselineTag(rulesBody))
	})
	base = s.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchRaidRules(context.Background(), "")
	if err != nil || got.NotModified || got.NoRules || !bytes.Equal(got.Body, rulesBody) || got.ETag != baselineTag(rulesBody) {
		t.Fatalf("download: %+v, %v", got, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("%d requests; want exactly one (no retries at start)", hits.Load())
	}
	// The exact bytes, never compressed: the ETag names them.
	if strings.Join(encodings, ",") != "identity" {
		t.Fatalf("Accept-Encoding %q", encodings)
	}
}

func TestRaidRulesConditionalRequestAndWeakTag(t *testing.T) {
	strong := baselineTag(rulesBody)
	var sent []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, strings.Join(r.Header.Values("If-None-Match"), "|"))
		if r.Header.Get("If-None-Match") == strong {
			w.Header().Set("ETag", strong)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		serveBaseline(w, rulesBody, "W/"+strong)
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchRaidRules(context.Background(), "W/"+strong) // a weak cached tag is never sent
	if err != nil || !bytes.Equal(got.Body, rulesBody) || got.ETag != strong {
		t.Fatalf("weak tag naming the body: %+v, %v", got, err)
	}
	got, err = c.FetchRaidRules(context.Background(), got.ETag)
	if err != nil || !got.NotModified || got.Body != nil || got.NoRules {
		t.Fatalf("304: %+v, %v", got, err)
	}
	if strings.Join(sent, ",") != ","+strong {
		t.Fatalf("If-None-Match sent %q", sent)
	}
}

// 404 no_rules (nothing saved yet) is an answer, not a failure; every other
// refusal is a Refusal, and none of them unlinks the app, a 401 included.
func TestRaidRulesNoRulesAndSiteRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, body, media, code string
		status                  int
		noRules                 bool
	}{
		{"no_rules", `{"error":"no_rules"}`, "application/json", "", 404, true},
		{"other 404 code", `{"error":"not_found"}`, "application/json", "not_found", 404, false},
		{"html 404", `<html>missing</html>`, "text/html", "unexpected_response", 404, false},
		{"server_error", `{"error":"server_error"}`, "application/json", "server_error", 500, false},
		{"gateway html", `<html>bad gateway</html>`, "text/html", "unexpected_response", 502, false},
		{"not member", `{"error":"not_member"}`, "application/json", "not_member", 403, false},
		{"revoked link", `{"error":"revoked"}`, "application/json", "revoked", 401, false},
		{"unauthorized", `{"error":"unauthorized"}`, "application/json", "unauthorized", 401, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", tc.media)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			got, err := c.FetchRaidRules(context.Background(), baselineTag(rulesBody))
			if tc.noRules {
				if err != nil || !got.NoRules || got.Body != nil || got.NotModified {
					t.Fatalf("no_rules: %+v, %v", got, err)
				}
			} else {
				var r *Refusal
				if !errors.As(err, &r) || r.Status != tc.status || r.Code != tc.code || got.Body != nil || got.NoRules {
					t.Fatalf("%+v, %v (%+v)", got, err, r)
				}
			}
			if hits.Load() != 1 {
				t.Fatalf("%d requests; a start-up read is never retried", hits.Load())
			}
			if !c.Linked() {
				t.Fatalf("unlinked after %s", tc.name)
			}
		})
	}
}

func TestRaidRulesSizeCapAndTag(t *testing.T) {
	if RaidRulesMaxBytes != 256*1024 {
		t.Fatalf("rules cap %d; the site stores at most 256 KiB", RaidRulesMaxBytes)
	}
	exact := bytes.Repeat([]byte(" "), RaidRulesMaxBytes)
	over := bytes.Repeat([]byte(" "), RaidRulesMaxBytes+5000)
	for _, tc := range []struct {
		name string
		body []byte
		tag  string
		ok   bool
	}{
		{"exact cap", exact, baselineTag(exact), true},
		{"cap plus one", over[:RaidRulesMaxBytes+1], baselineTag(over[:RaidRulesMaxBytes+1]), false},
		{"far over", over, baselineTag(over), false},
		{"other body's hash", rulesBody, baselineTag([]byte("{}")), false},
		{"missing tag", rulesBody, "", false},
		{"weak tag of another body", rulesBody, "W/" + baselineTag([]byte("{}")), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewClient("https://site.invalid", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			var read atomic.Int64
			c.api.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				h := http.Header{}
				h.Set("Content-Type", "application/json")
				if tc.tag != "" {
					h.Set("ETag", tc.tag)
				}
				return &http.Response{StatusCode: 200, Header: h, Body: countingBody{bytes.NewReader(tc.body), &read}, Request: r}, nil
			})
			got, err := c.FetchRaidRules(context.Background(), "")
			if tc.ok != (err == nil) || tc.ok != bytes.Equal(got.Body, tc.body) {
				t.Fatalf("len %d: err %v, body %d", len(tc.body), err, len(got.Body))
			}
			if !tc.ok && (!errors.Is(err, ErrRaidRulesRefused) || got.Body != nil) {
				t.Fatalf("not refused: %v", err)
			}
			if read.Load() > int64(RaidRulesMaxBytes)+1 {
				t.Fatalf("read %d bytes; the cap stops at %d", read.Load(), RaidRulesMaxBytes+1)
			}
		})
	}
}

func TestRaidRulesFetchStopsAtTheCallerDeadline(t *testing.T) {
	release := make(chan struct{})
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	got, err := c.FetchRaidRules(ctx, "")
	if err == nil || got.Body != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("hanging site: %+v, %v after %v", got, err, time.Since(start))
	}
	if !c.Linked() {
		t.Fatal("a timeout must not unlink")
	}
}

// The site serves the officers' avoidable section only to a reader that says
// it reads it (1.9.11 and later); an older app is served the document without
// it. The app always says so, on every rules request.
func TestRaidRulesRequestDeclaresAvoidableReader(t *testing.T) {
	var got []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, strings.Join(r.Header.Values("X-Raid-Rules-Reader"), "|"))
		serveBaseline(w, rulesBody, baselineTag(rulesBody))
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	if _, err := c.FetchRaidRules(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.FetchRaidRules(context.Background(), baselineTag(rulesBody)); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "avoidable-1" || got[1] != "avoidable-1" {
		t.Fatalf("reader header %q", got)
	}
	// The baseline read is unchanged: it carries no rules reader.
	got = nil
	if _, err := c.FetchBaseline(context.Background(), ""); err != nil && !errors.Is(err, ErrBaselineRefused) {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "" {
		t.Fatalf("baseline request reader header %q", got)
	}
}

// The header and token are the ones the site's reader floor checks: the shared
// fixture raid-rules-reader/reader.json (a byte-identical copy of the site's).
// The floor is 1.9.11: 1.9.10 and older refuse $.avoidable (unknown_key), and
// 1.9.11 is the first release that reads it and keeps the extended rules in
// their own cache file.
func TestRaidRulesReaderMatchesSiteFixture(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "cfg", "testdata", "hosted-rules", "raid-rules-reader", "reader.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Header          string `json:"header"`
		AvoidableReader string `json:"avoidableReader"`
		Floor           string `json:"floor"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.Header != RaidRulesReaderHeader || r.AvoidableReader != RaidRulesReader || r.Floor != "1.9.11" {
		t.Fatalf("fixture %+v; app %q %q", r, RaidRulesReaderHeader, RaidRulesReader)
	}
}
