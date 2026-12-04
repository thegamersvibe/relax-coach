package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// These transport tests deliberately supply an admitted browser-session fixture.
// PR #2 does NOT admit a device token; the device-only test below pins that gap.
func TestNightTransportWithAdmittedSession(t *testing.T) {
	raw := []byte(`{"kind":"raid","synthetic":"original UTF-8 bytes <>& with fixed 87.0"}`)
	var origin string
	calls := []string{}
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/storage/night" {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Content-Type") != "application/gzip" || r.Header.Get("x-upsert") != "false" {
				t.Error("storage credential/MIME boundary")
			}
			z, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			defer z.Close()
			b, err := io.ReadAll(z)
			if err != nil || !bytes.Equal(b, raw) {
				t.Error("original bytes not preserved")
			}
			reply(w, 200, map[string]string{"Key": "night"})
			return
		}
		if _, err := r.Cookie("test-session"); err != nil {
			reply(w, 401, map[string]any{"error": "unauthorized", "refusals": []string{"unauthorized"}})
			return
		}
		if r.Header.Get("Origin") != origin {
			t.Error("Origin required by PR #2")
		}
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			b, _ := io.ReadAll(r.Body)
			if len(b) != 0 {
				t.Error("URL route must have empty body, no filename")
			}
			http.SetCookie(w, &http.Cookie{Name: "night_ticket_synthetic", Value: "synthetic-receipt", Path: "/api/raid-nights", HttpOnly: true})
			reply(w, 200, map[string]any{"path": "night-files/12345678-1234-4234-9234-123456789abc.json.gz", "signedUrl": origin + "/storage/night", "maxBytes": 8 << 20, "maxDecompressedBytes": 32 << 20})
		case "/api/raid-nights/confirm":
			decodeBody(t, r, map[string]string{"path": "night-files/12345678-1234-4234-9234-123456789abc.json.gz"})
			receipt, err := r.Cookie("night_ticket_synthetic")
			if err != nil || receipt.Value != "synthetic-receipt" {
				t.Error("receipt cookie missing")
			}
			reply(w, 200, map[string]any{"ok": true, "action": "insert", "id": "synthetic-night-row", "duplicateOf": nil})
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	})
	origin = s.URL
	_ = c.saveToken(testToken)
	u, _ := url.Parse(s.URL)
	c.api.Jar.SetCookies(u, []*http.Cookie{{Name: "test-session", Value: "synthetic", Path: "/"}})
	result, err := c.UploadNight(context.Background(), NightFile{Name: "raid-20260101-aaaaaaaa.json", Bytes: raw})
	if err != nil || result.Action != "insert" {
		t.Fatalf("night: %+v %v", result, err)
	}
	if strings.Join(calls, "|") != "POST /api/raid-nights/upload-url|PUT /storage/night|POST /api/raid-nights/confirm" {
		t.Fatal(calls)
	}
}
func TestNightDeviceOnlyIsRefusedByCurrentSite(t *testing.T) {
	calls := 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			t.Error("device auth")
		}
		reply(w, 401, map[string]any{"error": "unauthorized", "refusals": []string{"unauthorized"}})
	})
	_ = c.saveToken(testToken)
	_, err := c.UploadNight(context.Background(), NightFile{Name: "raid-synthetic.json", Bytes: []byte(`{"kind":"raid"}`)})
	var refusal *Refusal
	if !AsRefusal(err, &refusal) || refusal.Status != 401 || calls != 1 {
		t.Fatalf("must not invent W6: %v %d", err, calls)
	}
}
func TestNightAllRefusalCodes(t *testing.T) {
	groups := map[int][]string{
		400: {"unexpected_body", "invalid_json", "invalid_confirm", "not_gzip", "invalid_gzip", "object_size_mismatch", "invalid_utf8", "invalid_schema", "noncanonical_json", "content_hash_mismatch", "no_boss_fight", "night_id_mismatch"},
		401: {"unauthorized"}, 403: {"forbidden", "invalid_origin", "unissued_path"},
		413: {"body_too_large", "file_too_large", "decompressed_too_large"}, 415: {"unsupported_media_type", "unsupported_content_encoding"},
		503: {"unavailable", "cleanup_failed", "invalid_object_metadata"},
	}
	for status, codes := range groups {
		for _, code := range codes {
			t.Run(code, func(t *testing.T) {
				c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
					reply(w, status, map[string]any{"error": code, "refusals": []string{code}})
				})
				_ = c.saveToken(testToken)
				_, err := c.UploadNight(context.Background(), NightFile{Name: "raid-synthetic.json", Bytes: []byte(`{"kind":"raid"}`)})
				var refusal *Refusal
				if !AsRefusal(err, &refusal) || refusal.Status != status || refusal.Code != code {
					t.Fatalf("lost refusal %v", err)
				}
				if strings.Contains(err.Error(), "_") || strings.Contains(err.Error(), testToken) {
					t.Fatal("not plain safe words", err)
				}
			})
		}
	}
}
