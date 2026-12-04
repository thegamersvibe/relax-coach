package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

type nativeLinkFake struct{ calls atomic.Int32 }

func (f *nativeLinkFake) StartLink(ctx context.Context) (upload.Link, error) {
	f.calls.Add(1)
	return upload.Link{}, errors.New("synthetic link unavailable")
}
func (f *nativeLinkFake) PollLink(context.Context, upload.Link) (bool, error) {
	return false, errors.New("not polled")
}
func TestNativeUploadOffBlocksLinkAtBridge(t *testing.T) {
	m, err := upload.NewManager(t.TempDir(), nativeUploadFake{})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	link := &nativeLinkFake{}
	b := newNativeBridge(&App{}, true, nativeServices{uploads: m, linker: link, open: func(string) error { return nil }})
	_, err = b.Call("linkCompanion", nil)
	b.Close()
	if err == nil || link.calls.Load() != 0 {
		t.Fatalf("off initiated link: err=%v calls=%d", err, link.calls.Load())
	}
}
func TestNativeUploadFactoryStartupGates(t *testing.T) {
	for _, mode := range []string{"member", "off", "unlinked"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/api/companion/me" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer synthetic-device" {
					t.Error("unexpected startup request")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"role":"member","isOfficer":false}`))
			}))
			defer server.Close()
			dir := t.TempDir()
			if mode != "unlinked" {
				if err := os.WriteFile(filepath.Join(dir, "device-token"), []byte("synthetic-device"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			m, linker, err := newGuildUploads(server.URL, dir)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if linker == nil || calls.Load() != 0 {
				t.Fatal("factory performed network work")
			}
			if mode == "off" {
				if err = m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			m.Start()
			if mode == "member" {
				deadline := time.Now().Add(2 * time.Second)
				for m.Status().Role == "" && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if m.Status().Role != "member" || !m.Status().Enabled || calls.Load() != 1 {
					t.Fatal(m.Status())
				}
			} else {
				time.Sleep(30 * time.Millisecond)
				if calls.Load() != 0 {
					t.Fatal("startup network while " + mode)
				}
			}
		})
	}
	source, err := os.ReadFile("native_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "newDefaultGuildUploads()") || !strings.Contains(string(source), "services.uploads.Start()") {
		t.Fatal("production Windows startup does not compose uploads")
	}
}

type nativeUploadFake struct{}

func (nativeUploadFake) Linked() bool { return true }
func (nativeUploadFake) Me(context.Context) (upload.Identity, error) {
	return upload.Identity{Role: "member"}, nil
}
func (nativeUploadFake) UploadNight(context.Context, upload.NightFile) (upload.NightResult, error) {
	return upload.NightResult{}, nil
}
func (nativeUploadFake) UploadRaw(context.Context, upload.RawInput) error { return nil }
func (nativeUploadFake) AbandonRaw(context.Context, string) error         { return nil }

func TestNativeUploadPreferenceNoticeAndNoPageSecret(t *testing.T) {
	m, err := upload.NewManager(t.TempDir(), nativeUploadFake{})
	if err != nil {
		t.Fatal(err)
	}
	b := newNativeBridge(&App{}, true, nativeServices{uploads: m})
	defer b.Close()
	s, err := b.Call("guildUploadStatus", nil)
	if err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(s)
	if !strings.Contains(string(blob), `"Enabled":true`) || strings.Contains(string(blob), "Token") {
		t.Fatal(string(blob))
	}
	note, err := b.Call("guildUploadNotice", nil)
	if err != nil || note != upload.NoticeText {
		t.Fatalf("notice %v %v", note, err)
	}
	note, _ = b.Call("guildUploadNotice", nil)
	if note != "" {
		t.Fatal("notice repeated")
	}
	if _, err = b.Call("setRaidUpload", []json.RawMessage{json.RawMessage(`"false"`)}); err != nil {
		t.Fatal(err)
	}
	if m.Status().Enabled {
		t.Fatal("setting did not reach worker")
	}
	if _, err = b.Call("setRaidUpload", []json.RawMessage{json.RawMessage(`null`)}); err == nil {
		t.Fatal("null setting admitted")
	}
}
func TestNativeSiteApprovalURLScope(t *testing.T) {
	good := "https://relaxbro.app/link?code=ABCD2345"
	if err := validateExternalURL(good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://relaxbro.app/link?code=ABCD2345", "https://relaxbro.app/link?code=ABCD2345&token=private", "https://relaxbro.app/link?code=ABCD2345#x", "https://relaxbro.app/", "https://relaxbro.app.evil.invalid/link?code=ABCD2345", "https://relaxbro.app/link?code=abcd2345", "https://relaxbro.app:443/link?code=ABCD2345"} {
		if validateExternalURL(bad) == nil {
			t.Fatal("unsafe approval URL", bad)
		}
	}
}
func TestNativeRetryResumesStoppedUpload(t *testing.T) {
	dir := t.TempDir()
	night := []byte(`{"kind":"raid","nightId":"` + strings.Repeat("a", 64) + `","loggers":["Example"],"sourceLog":{"sha256":"` + strings.Repeat("b", 64) + `","bytes":1},"fights":[{"type":"boss","partial":false}]}`)
	state := map[string]any{"jobs": []any{map[string]any{"ID": "stopped", "stopped": true, "Input": upload.RawInput{Path: "synthetic.log", Nights: []upload.NightFile{{Name: "raid-example.json", Bytes: night}}}}}}
	data, _ := json.Marshal(state)
	path := filepath.Join(dir, "upload-state.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := upload.NewManager(dir, nativeUploadFake{})
	if err != nil {
		t.Fatal(err)
	}
	b := newNativeBridge(&App{}, true, nativeServices{uploads: m})
	defer b.Close()
	if _, err = b.Call("retryRaidUpload", nil); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ Jobs []struct{ Stopped bool } }
	if json.Unmarshal(data, &saved) != nil || len(saved.Jobs) != 1 || saved.Jobs[0].Stopped {
		t.Fatal("retry did not resume stopped work")
	}
}

func TestNativeUploadControlsRendered(t *testing.T) {
	html, err := renderNativeShell(View{}, true, "synthetic-bridge")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Raid night JSON file (night-*.json or raid-*.json)", "Dungeon night files are not uploaded.", "Local report · optional guild uploads", "Link to relaxbro.app", "raid-upload-enabled", "raid-upload-notice", "raid-upload-status", "night-upload-path", "raw-upload-path", "Local combat logs are never moved or deleted"} {
		if !strings.Contains(html, text) {
			t.Error("missing", text)
		}
	}
}
