package upload

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const testToken = "synthetic-device-secret"

func decodeBody(t *testing.T, r *http.Request, want any) {
	t.Helper()
	var got any
	if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
		t.Errorf("body: %v", err)
		return
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("body %s; want %s", a, b)
	}
}
func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
func testClient(t *testing.T, h http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c, err := NewClient(s.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.backoff = time.Millisecond
	return c, s
}
func TestLinkStoreAndOfficerContract(t *testing.T) {
	polls := 0
	var origin string
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/companion/link/start":
			if r.Method != "POST" || r.Header.Get("Authorization") != "" {
				t.Error("link start request")
			}
			decodeBody(t, r, map[string]any{"deviceName": "Relax Coach"})
			reply(w, 200, map[string]any{"code": "ABCD2345", "pollToken": "synthetic-poll", "expiresAt": time.Now().Add(time.Minute).UTC().Format(time.RFC3339), "approveUrl": origin + "/link?code=ABCD2345"})
		case "/api/companion/link/poll":
			decodeBody(t, r, map[string]any{"pollToken": "synthetic-poll"})
			polls++
			if polls == 1 {
				reply(w, 200, map[string]any{"status": "pending"})
				return
			}
			reply(w, 200, map[string]any{"status": "approved", "deviceToken": testToken, "deviceId": "synthetic-device"})
		case "/api/companion/me":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+testToken {
				t.Error("device auth must be Bearer")
			}
			reply(w, 200, map[string]any{"role": "officer", "isOfficer": true})
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			reply(w, 404, map[string]string{"error": "not_found"})
		}
	})
	origin = s.URL
	ctx := context.Background()
	link, err := c.StartLink(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if link.ApproveURL != origin+"/link?code=ABCD2345" {
		t.Fatal("approval URL")
	}
	if done, err := c.PollLink(ctx, link); err != nil || done {
		t.Fatalf("pending: %v %v", done, err)
	}
	if done, err := c.PollLink(ctx, link); err != nil || !done {
		t.Fatalf("approved: %v %v", done, err)
	}
	st, err := os.Stat(filepath.Join(c.dir, "device-token"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no POSIX mode bits (Go reports 0666 for any writable file);
	// there the token is DPAPI-encrypted per user (token_windows.go).
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatalf("token mode %o", st.Mode().Perm())
	}
	reloaded, err := NewClient(s.URL, c.dir)
	if err != nil {
		t.Fatal(err)
	}
	me, err := reloaded.Me(ctx)
	if err != nil || !me.IsOfficer || me.Role != "officer" {
		t.Fatalf("me: %+v %v", me, err)
	}
	projection, _ := json.Marshal(link)
	if strings.Contains(string(projection), "synthetic-poll") || strings.Contains(string(projection), testToken) {
		t.Fatal("secret in page projection")
	}
}

func TestLinkRefusalsAreSafeAndNotRetried(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{404, "not_found"}, {410, "expired"}, {410, "consumed"}, {401, "revoked"}, {403, "blocked"}, {403, "not_member"}} {
		t.Run(tc.code, func(t *testing.T) {
			calls := 0
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				reply(w, tc.status, map[string]string{"error": tc.code, "message": testToken})
			})
			_, err := c.Me(context.Background())
			if err == nil || strings.Contains(err.Error(), testToken) || calls != 0 {
				t.Fatalf("unlinked must be local: %v %d", err, calls)
			}
			if err = c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			_, err = c.Me(context.Background())
			var refusal *Refusal
			if !AsRefusal(err, &refusal) || refusal.Code != tc.code || refusal.Status != tc.status || calls != 1 {
				t.Fatalf("refusal: %v calls=%d", err, calls)
			}
		})
	}
}
