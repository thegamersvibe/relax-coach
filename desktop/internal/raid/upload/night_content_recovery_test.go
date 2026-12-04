package upload

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func contentRecoveryClient(t *testing.T) (*Client, NightFile, *atomic.Int32, *atomic.Bool) {
	t.Helper()
	var confirms atomic.Int32
	var accept atomic.Bool
	var origin string
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			reply(w, 200, map[string]any{"path": "night-files/invented.json.gz", "ticket": "invented-ticket", "signedUrl": origin + "/night-storage", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
		case "/night-storage":
			_, _ = io.Copy(io.Discard, r.Body)
			reply(w, 200, map[string]any{})
		case "/api/raid-nights/confirm":
			confirms.Add(1)
			if accept.Load() {
				reply(w, 200, map[string]any{"ok": true, "id": "invented-night", "action": "insert"})
			} else {
				reply(w, 400, map[string]string{"error": "invalid_schema"})
			}
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	})
	origin = server.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	file := rawInput(t, []byte("Invented recoverable night bytes\n")).Nights[0]
	return c, file, &confirms, &accept
}

func contentMemoPath(c *Client, file NightFile) string {
	return filepath.Join(c.dir, "night-refused-"+nightContentHash(file.Bytes)+".json")
}

func TestDamagedNightContentMemoDoesNotBlockAndIsReplaced(t *testing.T) {
	for _, damage := range []string{"broken-json", "wrong-field-type", "future-timestamp"} {
		t.Run(damage, func(t *testing.T) {
			c, file, confirms, _ := contentRecoveryClient(t)
			if _, err := c.UploadNight(context.Background(), file); err == nil {
				t.Fatal("expected content refusal")
			}
			path := contentMemoPath(c, file)
			bad := []byte("{broken")
			if damage != "broken-json" {
				data, err := os.ReadFile(path)
				var memo map[string]any
				if err != nil || json.Unmarshal(data, &memo) != nil {
					t.Fatal("missing initial memo", err)
				}
				// The remaining decoded fields are current, unexpired and refusing.
				// Ignoring the decode error cannot hide behind expiry/version checks.
				if damage == "wrong-field-type" {
					memo["appVersion"] = 17
				} else {
					memo["refusedAt"] = time.Now().Add(24 * time.Hour)
				}
				bad, _ = json.Marshal(memo)
			}
			if err := os.WriteFile(path, bad, 0600); err != nil {
				t.Fatal(err)
			}
			_, err := c.UploadNight(context.Background(), file)
			var refusal *Refusal
			if !AsRefusal(err, &refusal) || refusal.Code != "invalid_schema" || confirms.Load() != 2 {
				t.Fatalf("damaged memo blocked server retry: %v calls=%d", err, confirms.Load())
			}
			data, err := os.ReadFile(path)
			var memo nightContentDenial
			if err != nil || json.Unmarshal(data, &memo) != nil || memo.Code != "invalid_schema" || memo.RefusedAt.IsZero() {
				t.Fatal("damaged memo not overwritten", err)
			}
			_, _ = c.UploadNight(context.Background(), file)
			if confirms.Load() != 2 {
				t.Fatal("replacement memo not honored")
			}
		})
	}
}

func TestUnreadableNightContentMemoIsAbsent(t *testing.T) {
	c, file, confirms, accept := contentRecoveryClient(t)
	path := contentMemoPath(c, file)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	// A non-file at the memo path is unreadable as a memo, even when run as root.
	accept.Store(true)
	result, err := c.UploadNight(context.Background(), file)
	if err != nil || !result.OK || confirms.Load() != 1 {
		t.Fatalf("unreadable memo blocks publication: %v", err)
	}
}

func TestNightContentMemoVersionChangeClears(t *testing.T) {
	for _, field := range []string{"appVersion", "siteSchemaVersion"} {
		t.Run(field, func(t *testing.T) {
			c, file, confirms, accept := contentRecoveryClient(t)
			if _, err := c.UploadNight(context.Background(), file); err == nil {
				t.Fatal("expected content refusal")
			}
			path := contentMemoPath(c, file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var memo map[string]any
			if json.Unmarshal(data, &memo) != nil {
				t.Fatal("invalid memo")
			}
			if field == "appVersion" {
				memo[field] = "different-app-version"
			} else {
				memo[field] = 2
			}
			data, _ = json.Marshal(memo)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			c, err = NewClient(c.base, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			accept.Store(true)
			result, err := c.UploadNight(context.Background(), file)
			if err != nil || !result.OK || confirms.Load() != 2 {
				t.Fatalf("version change kept stale memo: %v", err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("stale memo not cleared", err)
			}
		})
	}
}

func TestNightContentMemoExpiresAfterSevenDays(t *testing.T) {
	if NightRefusalTTL != 7*24*time.Hour {
		t.Fatal("refusal TTL must be seven days")
	}
	c, file, confirms, accept := contentRecoveryClient(t)
	_, err := c.UploadNight(context.Background(), file)
	if err == nil || confirms.Load() != 1 {
		t.Fatal("refusal not reached", err)
	}
	path := contentMemoPath(c, file)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var memo map[string]any
	if json.Unmarshal(data, &memo) != nil {
		t.Fatal("invalid memo")
	}
	memo["refusedAt"] = time.Now().Add(-7 * 24 * time.Hour)
	data, _ = json.Marshal(memo)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	accept.Store(true)
	result, err := c.UploadNight(context.Background(), file)
	if err != nil || !result.OK || confirms.Load() != 2 {
		t.Fatalf("seven-day-old memo blocks accepted content: %v confirms=%d", err, confirms.Load())
	}
}
