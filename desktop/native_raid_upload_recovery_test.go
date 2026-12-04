package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeUploadProtectedTokenRecoveryKeepsLinkAction(t *testing.T) {
	started := make(chan struct{}, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/companion/link/start" {
			t.Error("unexpected request")
		}
		started <- struct{}{}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"unavailable"}`))
	}))
	defer s.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "upload-state.json"), []byte(`{"enabled":true,"noticeSeen":true,"jobs":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "device-token"), []byte("RC-DPAPI-v1\nunreadable"), 0600); err != nil {
		t.Fatal(err)
	}
	m, linker, err := newGuildUploads(s.URL, dir)
	if err != nil {
		t.Fatal("factory disabled linking:", err)
	}
	b := newNativeBridge(&App{}, true, nativeServices{uploads: m, linker: linker, open: func(string) error { return nil }})
	defer b.Close()
	if got := b.uploadStatus(); !got.Enabled || got.Linked || got.Message != "This PC needs to be linked again" {
		t.Fatalf("wrong recovered status: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "device-token")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed token retained:", err)
	}
	if _, err := b.Call("linkCompanion", nil); err != nil {
		t.Fatal("relink action refused:", err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("enabled recovery never started linking")
	}
}
