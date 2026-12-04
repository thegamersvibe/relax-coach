package upload

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestStartupRemovesOnlyOwnedCrashStaging(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "staging", "raw-crashed", "part-000.gz")
	_ = os.MkdirAll(filepath.Dir(staged), 0700)
	_ = os.WriteFile(staged, []byte("staged bytes"), 0600)
	neighbor := filepath.Join(dir, "staging", "keep-me")
	_ = os.WriteFile(neighbor, []byte("not staging"), 0600)
	source := filepath.Join(dir, "source.log")
	_ = os.WriteFile(source, []byte("original"), 0600)
	external := t.TempDir()
	outside := filepath.Join(external, "source.log")
	_ = os.WriteFile(outside, []byte("external original"), 0600)
	_ = os.Symlink(external, filepath.Join(dir, "staging", "raw-link"))
	if _, err := NewClient("http://127.0.0.1:9", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Error("crashed staging retained")
	}
	for _, path := range []string{neighbor, source, outside} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("unowned file removed", err)
		}
	}
}
func TestStartupDoesNotFollowStagingRootLink(t *testing.T) {
	dir := t.TempDir()
	external := t.TempDir()
	outside := filepath.Join(external, "raw-crashed", "part.gz")
	_ = os.MkdirAll(filepath.Dir(outside), 0700)
	_ = os.WriteFile(outside, []byte("external"), 0600)
	if err := os.Symlink(external, filepath.Join(dir, "staging")); err != nil {
		t.Skip(err)
	}
	_, _ = NewClient("http://127.0.0.1:9", dir)
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("followed staging root link")
	}
}
func TestSiteRejectsJSONWithWrongContentType(t *testing.T) {
	for _, mime := range []string{"text/html", "text/plain", ""} {
		t.Run(mime, func(t *testing.T) {
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header()["Content-Type"] = []string{mime}
				_, _ = w.Write([]byte(`{"role":"officer","isOfficer":true}`))
			})
			_ = c.saveToken(testToken)
			if _, err := c.Me(context.Background()); err == nil {
				t.Fatal("accepted JSON from wrong MIME")
			}
		})
	}
}
