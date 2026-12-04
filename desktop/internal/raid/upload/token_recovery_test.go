package upload

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProtectedTokenFailureAllowsRelink(t *testing.T) {
	for _, mode := range []string{"decrypt-failed", "unsupported-envelope", "invalid-cleartext"} {
		t.Run(mode, func(t *testing.T) {
			var origin string
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/companion/link/start":
					reply(w, 200, map[string]any{"code": "ABCD2345", "pollToken": "synthetic-poll", "expiresAt": time.Now().Add(time.Minute), "approveUrl": origin + "/link?code=ABCD2345"})
				case "/api/companion/link/poll":
					reply(w, 200, map[string]any{"status": "approved", "deviceToken": testToken, "deviceId": "synthetic-device"})
				default:
					t.Error("unexpected network request")
					reply(w, 404, map[string]string{"error": "not_found"})
				}
			}))
			defer s.Close()
			origin = s.URL
			dir := t.TempDir()
			if err := privateWrite(dir, "upload-state.json", []byte(`{"enabled":true,"noticeSeen":true,"jobs":[]}`)); err != nil {
				t.Fatal(err)
			}
			if err := privateWrite(dir, "device-token", append(append([]byte(nil), tokenEnvelope...), []byte("unreadable")...)); err != nil {
				t.Fatal(err)
			}
			codec := syntheticTokenCodec()
			switch mode {
			case "decrypt-failed":
				codec.open = func([]byte) ([]byte, error) { return nil, errors.New("private provider detail") }
			case "unsupported-envelope":
				codec = tokenCodec{}
			case "invalid-cleartext":
				codec.open = func([]byte) ([]byte, error) { return []byte("invalid\ncredential"), nil }
			}
			c, err := newClientWithTokenCodec(origin, dir, codec)
			if err != nil {
				t.Fatal("protected token prevents relinking:", err)
			}
			if c.Linked() {
				t.Fatal("failed token was admitted")
			}
			if _, err := os.Stat(filepath.Join(dir, "device-token")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed token retained:", err)
			}
			m, err := NewManager(dir, c)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			status := m.Status()
			if !status.Enabled || status.Linked || status.Message != "This PC needs to be linked again" {
				t.Fatalf("relink notice/settings lost: %+v", status)
			}
			link, err := c.StartLink(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if done, err := c.PollLink(context.Background(), link); err != nil || !done {
				t.Fatalf("relink failed: %v", err)
			}
			if !m.Status().Linked || m.Status().Message == status.Message {
				t.Fatal("relink did not clear notice")
			}
			saved, err := os.ReadFile(filepath.Join(dir, "device-token"))
			if err != nil {
				t.Fatal(err)
			}
			if codec.encrypted && (!bytes.HasPrefix(saved, tokenEnvelope) || bytes.Contains(saved, []byte(testToken))) {
				t.Fatal("relink lost protection")
			}
		})
	}
}
