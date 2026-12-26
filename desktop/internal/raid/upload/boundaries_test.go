package upload

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestLimitsAndEmptyIdentity(t *testing.T) {
	m := Manifest{FormatVersion: 1, RawHash: strings.Repeat("a", 64), RawBytes: RawMaxBytes, PartCount: 60, Logger: "Synthetic-Realm", NightIDs: []string{strings.Repeat("b", 64)}}
	for i := 0; i < 60; i++ {
		m.Parts = append(m.Parts, PartDigest{Digest: Digest{strings.Repeat("c", 64), PartMaxBytes}, RawSHA256: strings.Repeat("d", 64), RawBytes: RawMaxBytes / 60})
	}
	m.Parts[len(m.Parts)-1].RawBytes += RawMaxBytes % 60
	m.PartsDigest = orderedPartsDigest(m.Parts)
	if !validManifest(m) {
		t.Fatal("exact caps refused")
	}
	tests := []struct {
		name   string
		change func(*Manifest)
	}{
		{"raw over cap", func(m *Manifest) { m.RawBytes++ }},
		{"61 parts", func(m *Manifest) { m.PartCount++; m.Parts = append(m.Parts, m.Parts[0]) }},
		{"oversize part", func(m *Manifest) { m.Parts = append([]PartDigest(nil), m.Parts...); m.Parts[0].Bytes++ }},
		{"no night", func(m *Manifest) { m.NightIDs = nil }},
		{"empty night hash", func(m *Manifest) { m.NightIDs = []string{EmptyHash} }},
		{"empty raw hash", func(m *Manifest) { m.RawHash = EmptyHash }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bad := m
			tc.change(&bad)
			if validManifest(bad) {
				t.Fatal("invalid manifest admitted")
			}
		})
	}
}
func TestNightRefusalIncludesAllSafeReasons(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, 503, map[string]any{"error": "cleanup_failed", "refusals": []string{"no_boss_fight", "cleanup_failed"}})
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	_, err := c.UploadNight(context.Background(), NightFile{Name: "raid-synthetic.json", Bytes: []byte(`{"kind":"raid"}`)})
	if err == nil || !strings.Contains(err.Error(), "No completed boss fight") || !strings.Contains(err.Error(), "cleanup failed") {
		t.Fatalf("lost reasons: %v", err)
	}
}
func TestSecretNeverReachesRedirectTargetOrRefusalText(t *testing.T) {
	targetCalls := 0
	target, server := testClient(t, func(w http.ResponseWriter, r *http.Request) { targetCalls++; reply(w, 200, map[string]any{}) })
	_ = target
	calls := 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, server.URL+"/?secret="+testToken, 307)
	})
	_ = c.saveToken(testToken)
	_, err := c.Me(context.Background())
	if err == nil || strings.Contains(err.Error(), testToken) || targetCalls != 0 || calls != 3 {
		t.Fatalf("redirect or retry cap: %v target=%d source=%d", err, targetCalls, calls)
	}
}
func TestTokenStoreRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("unchanged"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "device-token")); err != nil {
		t.Skip("symlink unavailable")
	}
	if _, err := NewClient(SiteURL, dir); err == nil {
		t.Fatal("symlink accepted")
	}
	b, _ := os.ReadFile(outside)
	if string(b) != "unchanged" {
		t.Fatal("outside file changed")
	}
}
func TestPersistedQueueContainsNoToken(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, &testTransport{linked: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), testToken) || strings.Contains(strings.ToLower(string(b)), `"token":`) {
		t.Fatal("credential in queue")
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(b, &doc) != nil {
		t.Fatal("bad state")
	}
}
