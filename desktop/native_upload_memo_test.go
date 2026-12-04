package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

func nativeContentMemo(t *testing.T) (*upload.Manager, *upload.Client, string) {
	t.Helper()
	var origin string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			_ = json.NewEncoder(w).Encode(map[string]any{"path": "night-files/invented.json.gz", "ticket": "invented-ticket", "signedUrl": origin + "/night-storage", "maxBytes": upload.NightMaxBytes, "maxDecompressedBytes": upload.NightMaxRawBytes})
		case "/night-storage":
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, `{}`)
		case "/api/raid-nights/confirm":
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":"invalid_schema"}`)
		default:
			t.Error("unexpected route", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	origin = server.URL
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "device-token"), []byte("synthetic-device"), 0600); err != nil {
		t.Fatal(err)
	}
	m, linker, err := newGuildUploads(origin, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	c := linker.(*upload.Client)
	if _, err := c.UploadNight(context.Background(), upload.NightFile{Name: "night-invented.json", Bytes: []byte(`{"kind":"raid"}`)}); err == nil {
		t.Fatal("expected content refusal")
	}
	files, err := filepath.Glob(filepath.Join(dir, "night-refused-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal("missing content memo", err)
	}
	return m, c, files[0]
}

func TestNativeRetryUploadsClearsContentMemo(t *testing.T) {
	m, _, path := nativeContentMemo(t)
	b := newNativeBridge(&App{}, true, nativeServices{uploads: m})
	defer b.Close()
	if _, err := b.Call("retryRaidUpload", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("Settings Retry uploads retained content memo", err)
	}
	if !m.Status().Linked || !m.Status().Enabled {
		t.Fatal("retry changed link or opt-in")
	}
}

func TestNativeUploadMemoUsesAppAndSiteVersions(t *testing.T) {
	_, _, path := nativeContentMemo(t)
	data, err := os.ReadFile(path)
	var memo struct {
		AppVersion        string `json:"appVersion"`
		SiteSchemaVersion int    `json:"siteSchemaVersion"`
	}
	if err != nil || json.Unmarshal(data, &memo) != nil || memo.AppVersion != Version || memo.SiteSchemaVersion != upload.NightSchemaVersion {
		t.Fatalf("factory did not bind memo versions: %+v %v", memo, err)
	}
}
