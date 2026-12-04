package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Device contract pinned to site PR #8: no browser session or receipt cookies.
func TestNightTransportWithDeviceTicket(t *testing.T) {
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
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			reply(w, 401, map[string]any{"error": "unauthorized", "refusals": []string{"unauthorized"}})
			return
		}
		if r.Header.Get("Cookie") != "" {
			t.Error("device request used cookies")
		}
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			b, _ := io.ReadAll(r.Body)
			if len(b) != 0 {
				t.Error("URL route must have empty body, no filename")
			}
			reply(w, 200, map[string]any{"path": "night-files/12345678-1234-4234-9234-123456789abc.json.gz", "signedUrl": origin + "/storage/night", "maxBytes": 8 << 20, "maxDecompressedBytes": 32 << 20, "ticket": "1234567890." + strings.Repeat("c", 64)})
		case "/api/raid-nights/confirm":
			decodeBody(t, r, map[string]string{"path": "night-files/12345678-1234-4234-9234-123456789abc.json.gz", "ticket": "1234567890." + strings.Repeat("c", 64)})
			reply(w, 200, map[string]any{"ok": true, "action": "insert", "id": "synthetic-night-row", "duplicateOf": nil})
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	})
	origin = s.URL
	_ = c.saveToken(testToken)

	result, err := c.UploadNight(context.Background(), NightFile{Name: "raid-20260101-aaaaaaaa.json", Bytes: raw})
	if err != nil || result.Action != "insert" {
		t.Fatalf("night: %+v %v", result, err)
	}
	if strings.Join(calls, "|") != "POST /api/raid-nights/upload-url|PUT /storage/night|POST /api/raid-nights/confirm" {
		t.Fatal(calls)
	}
	entries, _ := os.ReadDir(c.dir)
	for _, entry := range entries {
		data, _ := os.ReadFile(filepath.Join(c.dir, entry.Name()))
		if strings.Contains(string(data), "1234567890."+strings.Repeat("c", 64)) {
			t.Fatal("ticket persisted")
		}
	}
}
func TestNightRevokedDeviceRequiresRelink(t *testing.T) {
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
		t.Fatalf("revoked device: %v %d", err, calls)
	}
	for range 3 {
		_, _ = c.UploadNight(context.Background(), NightFile{Name: "night-example.json", Bytes: []byte(`{"kind":"raid"}`)})
	}
	if c.Linked() || calls != 1 {
		t.Fatal("401 did not require relinking")
	}
	fresh, e := NewClient(c.base, c.dir)
	if e != nil || fresh.Linked() {
		t.Fatal("revoked token restored after restart")
	}

}
func TestNightPermissionRefusalWaitsForRoleChangeOrRelink(t *testing.T) {
	for _, change := range []string{"role", "relink"} {
		t.Run(change, func(t *testing.T) {
			role := "member"
			calls := 0
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/companion/me" {
					reply(w, 200, Identity{Role: role, IsOfficer: role == "officer"})
					return
				}
				calls++
				reply(w, 403, map[string]string{"error": "forbidden"})
			})
			_ = c.saveToken(testToken)
			_, _ = c.Me(context.Background())
			night := NightFile{Name: "night-example.json", Bytes: []byte(`{"kind":"raid"}`)}
			for range 3 {
				_, _ = c.UploadNight(context.Background(), night)
			}
			if calls != 1 {
				t.Fatalf("permission refusal hammered %d times", calls)
			}
			fresh, err := NewClient(c.base, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			c = fresh
			_, _ = c.Me(context.Background())
			_, _ = c.UploadNight(context.Background(), night)
			if calls != 1 {
				t.Fatal("restart forgot permission refusal")
			}
			if change == "role" {
				role = "officer"
				_, _ = c.Me(context.Background())
			} else {
				_ = c.saveToken("another-synthetic-device")
			}
			_, _ = c.UploadNight(context.Background(), night)
			if calls != 2 {
				t.Fatal("permission was not rechecked")
			}
		})
	}
}

func TestNightTicketCannotCrossRelink(t *testing.T) {
	var c *Client
	var origin string
	confirms := 0
	client, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			reply(w, 200, map[string]any{"path": "night-files/example.json.gz", "signedUrl": origin + "/storage/night", "ticket": "opaque-device-ticket", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
		case "/storage/night":
			_, _ = io.Copy(io.Discard, r.Body)
			if err := c.saveToken("new-synthetic-device"); err != nil {
				t.Error(err)
			}
			reply(w, 200, map[string]any{})
		case "/api/raid-nights/confirm":
			confirms++
			reply(w, 200, map[string]any{"ok": true, "action": "insert", "id": "example"})
		}
	})
	c = client
	origin = s.URL
	_ = c.saveToken(testToken)
	_, err := c.UploadNight(context.Background(), NightFile{Name: "night-example.json", Bytes: []byte(`{"kind":"raid"}`)})
	if err == nil || confirms != 0 {
		t.Fatal("old-device ticket sent after relinking")
	}
	if !c.Linked() || c.token != "new-synthetic-device" {
		t.Fatal("new device link was discarded")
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
