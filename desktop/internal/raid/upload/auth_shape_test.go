package upload

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// A proxy's HTML/foreign JSON 401 is not evidence that our device was revoked.
func TestForeign401KeepsLinkAndBacksOff(t *testing.T) {
	for _, tc := range []struct{ name, mime, body string }{
		{"html", "text/html", "<html>Authentication Required</html>"},
		{"foreign-json", "application/json", `{"message":"Unauthorized"}`},
		{"foreign-code", "application/json", `{"error":"host_auth_required"}`},
		{"other-site-code", "application/json", `{"error":"forbidden"}`},
		{"malformed-json", "application/json", `{"error":"unauthorized","refusals":false}`},
		{"invalid-json", "application/json", `{"error":"unauthorized"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var times []time.Time
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				times = append(times, time.Now())
				mu.Unlock()
				w.Header().Set("Content-Type", tc.mime)
				w.WriteHeader(401)
				_, _ = io.WriteString(w, tc.body)
			})
			c.backoff = 10 * time.Millisecond
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			_, err := c.Me(context.Background())
			var refusal *Refusal
			if !AsRefusal(err, &refusal) || refusal.Status != 401 || !retryable(err) {
				t.Fatalf("foreign 401 not transient: %+v", err)
			}
			if !c.Linked() {
				t.Fatal("foreign 401 unlinked the device")
			}
			if _, err := os.Stat(filepath.Join(c.dir, "device-token")); err != nil {
				t.Fatal("token removed", err)
			}
			reopened, err := NewClient(c.base, c.dir)
			if err != nil || !reopened.Linked() {
				t.Fatal("link lost after reopen", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(times) != 3 {
				t.Fatalf("got %d attempts, want 3", len(times))
			}
			for i := 1; i < len(times); i++ {
				if times[i].Sub(times[i-1]) < c.backoff*time.Duration(1<<(i-1)) {
					t.Fatal("retry skipped backoff")
				}
			}
		})
	}
}

func TestSiteJSON401UnlinksWithSettingsMessage(t *testing.T) {
	for _, code := range []string{"unauthorized", "revoked"} {
		t.Run(code, func(t *testing.T) {
			calls := 0
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { calls++; reply(w, 401, map[string]string{"error": code}) })
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			_, err := c.Me(context.Background())
			if err == nil || err.Error() != "Link this PC again in Settings" || retryable(err) || c.Linked() || calls != 1 {
				t.Fatalf("site 401: err=%v linked=%t calls=%d", err, c.Linked(), calls)
			}
			if _, err := os.Stat(filepath.Join(c.dir, "device-token")); !os.IsNotExist(err) {
				t.Fatal("rejected token retained", err)
			}
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if m.Status().Message != "Link this PC again in Settings" {
				t.Fatal(m.Status().Message)
			}
		})
	}
}

// In particular, replacing every wrong-MIME HTTP status with 503 must fail.
func TestWrongMIMEPreservesExactHTTPStatus(t *testing.T) {
	for _, status := range []int{200, 401, 403, 404, 429, 500, 502, 503, 504} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, "<html>gateway</html>")
			})
			err := c.request(context.Background(), "GET", "/api/companion/me", nil, nil, false, false)
			var refusal *Refusal
			if !AsRefusal(err, &refusal) || refusal.Status != status {
				t.Fatalf("status %d was not preserved: %+v", status, refusal)
			}
		})
	}
}
