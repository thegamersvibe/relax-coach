package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

type nativeUploadFake struct{}

func (nativeUploadFake) Linked() bool { return true }
func (nativeUploadFake) Me(context.Context) (upload.Identity, error) {
	return upload.Identity{Role: "member"}, nil
}
func (nativeUploadFake) UploadNight(context.Context, upload.NightFile) (upload.NightResult, error) {
	return upload.NightResult{}, nil
}
func (nativeUploadFake) UploadRaw(context.Context, upload.RawInput) error { return nil }

func TestNativeUploadPreferenceNoticeAndNoPageSecret(t *testing.T) {
	m, err := upload.NewManager(t.TempDir(), nativeUploadFake{})
	if err != nil {
		t.Fatal(err)
	}
	b := newNativeBridge(&App{}, true, nativeServices{uploads: m})
	defer b.Close()
	s, err := b.Call("raidUploadStatus", nil)
	if err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(s)
	if !strings.Contains(string(blob), `"Enabled":true`) || strings.Contains(string(blob), "Token") {
		t.Fatal(string(blob))
	}
	note, err := b.Call("raidUploadNotice", nil)
	if err != nil || note != upload.NoticeText {
		t.Fatalf("notice %v %v", note, err)
	}
	note, _ = b.Call("raidUploadNotice", nil)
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
func TestNativeUploadControlsRendered(t *testing.T) {
	html, err := renderNativeShell(View{}, true, "synthetic-bridge")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Link to relaxbro.app", "raid-upload-enabled", "raid-upload-notice", "raid-upload-status", "night-upload-path", "raw-upload-path", "Local combat logs are never moved or deleted"} {
		if !strings.Contains(html, text) {
			t.Error("missing", text)
		}
	}
}
