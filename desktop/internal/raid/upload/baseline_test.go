package upload

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic bytes: the transport never interprets the snapshot, only its size and tag.
var baselineBody = []byte(`{"schema":1,"version":"2026-12-01.1","synthetic":true}`)

func baselineTag(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func serveBaseline(w http.ResponseWriter, body []byte, tag string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	if tag != "" {
		w.Header().Set("ETag", tag)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func TestBaselineNotLinkedMakesNoRequest(t *testing.T) {
	var hits atomic.Int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		serveBaseline(w, baselineBody, baselineTag(baselineBody))
	})
	got, err := c.FetchBaseline(context.Background(), baselineTag(baselineBody))
	if !errors.Is(err, ErrBaselineNotLinked) || got.Body != nil || got.NotModified {
		t.Fatalf("unlinked fetch: %+v, %v", got, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("unlinked app sent %d requests", hits.Load())
	}
}

func TestBaselineDownloadUsesDeviceLink(t *testing.T) {
	var hits atomic.Int32
	var base string
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/companion/baseline" || r.URL.RawQuery != "" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken || r.Header.Get("Origin") != base {
			t.Error("device link or origin missing")
		}
		if _, ok := r.Header["If-None-Match"]; ok {
			t.Error("If-None-Match sent without a cached tag")
		}
		serveBaseline(w, baselineBody, baselineTag(baselineBody))
	})
	base = s.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchBaseline(context.Background(), "")
	if err != nil || got.NotModified || !bytes.Equal(got.Body, baselineBody) || got.ETag != baselineTag(baselineBody) {
		t.Fatalf("download: %+v, %v", got, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("%d requests; want exactly one (no retries at start)", hits.Load())
	}
}

func TestBaselineConditionalRequestSendsCachedTag(t *testing.T) {
	cached := baselineTag(baselineBody)
	var sent []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, strings.Join(r.Header.Values("If-None-Match"), "|"))
		if r.Header.Get("If-None-Match") == cached {
			w.Header().Set("ETag", cached)
			w.Header().Set("Cache-Control", "private, no-store")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		serveBaseline(w, baselineBody, cached)
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchBaseline(context.Background(), cached)
	if err != nil || !got.NotModified || got.Body != nil {
		t.Fatalf("304: %+v, %v", got, err)
	}
	// Only a well-formed strong sha256 tag is ever sent; anything else is a plain GET.
	for _, bad := range []string{strings.Trim(cached, `"`), "W/" + cached, `"` + strings.Repeat("z", 64) + `"`, cached + "\r\nX: y", `"*"`} {
		if got, err = c.FetchBaseline(context.Background(), bad); err != nil || got.NotModified {
			t.Fatalf("malformed cached tag %q: %+v, %v", bad, got, err)
		}
	}
	want := []string{cached, "", "", "", "", ""}
	if strings.Join(sent, ",") != strings.Join(want, ",") {
		t.Fatalf("If-None-Match sent %q; want %q", sent, want)
	}
}

func TestBaselineNoBaselineAndSiteRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, body, media, code string
		status                  int
		unlink                  bool
	}{
		{"no_baseline", `{"error":"no_baseline"}`, "application/json", "no_baseline", 404, false},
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
			got, err := c.FetchBaseline(context.Background(), baselineTag(baselineBody))
			var r *Refusal
			if !errors.As(err, &r) || r.Status != tc.status || r.Code != tc.code || got.Body != nil || got.NotModified {
				t.Fatalf("%+v, %v (%+v)", got, err, r)
			}
			if hits.Load() != 1 {
				t.Fatalf("%d requests; a start-up read is never retried", hits.Load())
			}
			// This read is optional: no answer to it unlinks the app, a 401
			// included (a site-side scope or route bug must not unlink members).
			if c.Linked() == tc.unlink {
				t.Fatalf("linked=%v after %s", c.Linked(), tc.name)
			}
		})
	}
}

// countingBody records how many bytes the client actually pulled from the wire.
type countingBody struct {
	r    io.Reader
	read *atomic.Int64
}

func (b countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.read.Add(int64(n))
	return n, err
}
func (countingBody) Close() error { return nil }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBaselineSizeCap(t *testing.T) {
	if BaselineMaxBytes != 256*1024 {
		t.Fatalf("baseline cap %d; the site stores at most 256 KiB", BaselineMaxBytes)
	}
	exact := bytes.Repeat([]byte(" "), BaselineMaxBytes)
	over := bytes.Repeat([]byte(" "), BaselineMaxBytes+5000)
	for _, tc := range []struct {
		name string
		body []byte
		ok   bool
	}{{"exact cap", exact, true}, {"cap minus one", exact[1:], true}, {"cap plus one", over[:BaselineMaxBytes+1], false}, {"far over", over, false}} {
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
				h.Set("ETag", baselineTag(tc.body))
				return &http.Response{StatusCode: 200, Header: h, Body: countingBody{bytes.NewReader(tc.body), &read}, Request: r}, nil
			})
			got, err := c.FetchBaseline(context.Background(), "")
			if tc.ok != (err == nil) || tc.ok != bytes.Equal(got.Body, tc.body) {
				t.Fatalf("len %d: err %v, body %d", len(tc.body), err, len(got.Body))
			}
			if !tc.ok && (!errors.Is(err, ErrBaselineRefused) || got.Body != nil) {
				t.Fatalf("oversize not refused: %v", err)
			}
			if read.Load() > int64(BaselineMaxBytes)+1 {
				t.Fatalf("read %d bytes; the cap stops at %d", read.Load(), BaselineMaxBytes+1)
			}
		})
	}
}

func TestBaselineTagMustBeTheBodyHash(t *testing.T) {
	good := baselineTag(baselineBody)
	for _, tc := range []struct{ name, tag, media string }{
		{"other body's hash", baselineTag([]byte("{}")), "application/json"},
		{"missing tag", "", "application/json"},
		{"weak tag of another body", "W/" + baselineTag([]byte("{}")), "application/json"},
		{"lower-case weak marker", "w/" + good, "application/json"},
		{"weak unquoted tag", "W/" + strings.Trim(good, `"`), "application/json"},
		{"weak upper-case hex", "W/" + strings.ToUpper(good), "application/json"},
		{"weak marker twice", "W/W/" + good, "application/json"},
		{"unquoted tag", strings.Trim(good, `"`), "application/json"},
		{"upper-case hex", strings.ToUpper(good), "application/json"},
		{"not json", good, "text/html"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.media)
				if tc.tag != "" {
					w.Header().Set("ETag", tc.tag)
				}
				_, _ = w.Write(baselineBody)
			})
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			got, err := c.FetchBaseline(context.Background(), "")
			if !errors.Is(err, ErrBaselineRefused) || got.Body != nil {
				t.Fatalf("%s accepted: %+v, %v", tc.name, got, err)
			}
		})
	}
}

func TestBaselineFetchStopsAtTheCallerDeadline(t *testing.T) {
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
	got, err := c.FetchBaseline(ctx, "")
	if err == nil || got.Body != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("hanging site: %+v, %v after %v", got, err, time.Since(start))
	}
	if !c.Linked() {
		t.Fatal("a timeout must not unlink")
	}
}

// The baseline GET asks for the exact bytes (no compression), as the signed
// downloads do: an edge that compresses would otherwise weaken the ETag.
func TestBaselineAsksForUncompressedBytes(t *testing.T) {
	var encodings []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		encodings = append(encodings, strings.Join(r.Header.Values("Accept-Encoding"), "|"))
		serveBaseline(w, baselineBody, baselineTag(baselineBody))
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	for _, etag := range []string{"", baselineTag(baselineBody)} {
		if _, err := c.FetchBaseline(context.Background(), etag); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(encodings, ",") != "identity,identity" {
		t.Fatalf("Accept-Encoding sent %q; want identity on every baseline GET", encodings)
	}
}

// A weak tag is kept only when the hash inside it is the sha256 of the bytes;
// the reply and every later If-None-Match carry the strong form, and a 304 for
// it is still a 304.
func TestBaselineWeakTagNamingTheBodyIsAccepted(t *testing.T) {
	strong := baselineTag(baselineBody)
	var sent []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, strings.Join(r.Header.Values("If-None-Match"), "|"))
		if inm := r.Header.Get("If-None-Match"); inm == strong || inm == "W/"+strong {
			w.Header().Set("ETag", "W/"+strong)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		serveBaseline(w, baselineBody, "W/"+strong)
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchBaseline(context.Background(), "")
	if err != nil || got.NotModified || !bytes.Equal(got.Body, baselineBody) || got.ETag != strong {
		t.Fatalf("weak tag naming the body: %+v, %v", got, err)
	}
	got, err = c.FetchBaseline(context.Background(), got.ETag)
	if err != nil || !got.NotModified || got.Body != nil {
		t.Fatalf("304 after a weak tag: %+v, %v", got, err)
	}
	if strings.Join(sent, ",") != ","+strong {
		t.Fatalf("If-None-Match sent %q; want none, then the strong tag", sent)
	}
}
