package upload

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNightContentMemoOnlyFixedRefusals(t *testing.T) {
	for _, tc := range []struct {
		code         string
		status, want int
	}{
		{"invalid_utf8", 400, 1}, {"invalid_json", 400, 1}, {"invalid_schema", 400, 1},
		{"noncanonical_json", 400, 1}, {"content_hash_mismatch", 400, 1}, {"night_id_mismatch", 400, 1},
		{"no_boss_fight", 400, 1}, {"file_too_large", 413, 1}, {"decompressed_too_large", 413, 1},
		{"invalid_schema", 503, 2}, {"cleanup_failed", 503, 2}, {"try_again", 503, 2},
		{"quota_exceeded", 429, 2}, {"raw_hash_mismatch", 400, 2}, {"unissued_path", 403, 2},
		{"unknown_future_code", 400, 2},
	} {
		t.Run(tc.code+http.StatusText(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			var origin string
			c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/raid-nights/upload-url":
					reply(w, 200, map[string]any{"path": "night-files/content.json.gz", "ticket": "synthetic-ticket", "signedUrl": origin + "/storage", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
				case "/storage":
					_, _ = io.Copy(io.Discard, r.Body)
					reply(w, 200, map[string]any{})
				case "/api/raid-nights/confirm":
					calls.Add(1)
					reply(w, tc.status, map[string]any{"error": tc.code, "refusals": []string{tc.code, "invalid_schema"}, "message": testToken})
				default:
					t.Error("unexpected request")
				}
			})
			origin = s.URL
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			file := rawInput(t, []byte("Invented content class log\n")).Nights[0]
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := c.UploadNight(context.Background(), file); err == nil {
					t.Fatal("expected refusal")
				}
				var err error
				c, err = NewClient(origin, c.dir)
				if err != nil {
					t.Fatal(err)
				}
				file.Name = "night-renamed.json"
			}
			if calls.Load() != int32(tc.want) {
				t.Fatalf("confirm calls=%d, want=%d", calls.Load(), tc.want)
			}
			paths, err := filepath.Glob(filepath.Join(c.dir, "night-refused-*.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range paths {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, secret := range []string{testToken, "synthetic-ticket", origin, file.Name, "Invented"} {
					if strings.Contains(string(data), secret) {
						t.Fatal("private bytes in memo")
					}
				}
			}
		})
	}
}
