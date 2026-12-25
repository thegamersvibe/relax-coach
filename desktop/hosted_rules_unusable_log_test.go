package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// Review round 4 blocker 3: the log says "kept the cached copy" only when a
// cached copy scores. A cache this app does not use (here an older app wrote
// a newer revision under the legacy name only after a rollback) logs that the
// built-in rules score, when the site cannot be reached and when a download
// cannot be saved.
func TestHostedRulesNeverSaysKeptForAnUnusableCache(t *testing.T) {
	ext, err := os.ReadFile(filepath.Join("internal", "raid", "cfg", "testdata", "hosted-rules", "raid-rules-reader", "with-avoidable.json"))
	if err != nil {
		t.Fatal(err)
	}
	unusable := func(t *testing.T) string {
		dir := filepath.Join(t.TempDir(), "raid-rules")
		if _, err := raidrules.StoreHostedRules(dir, ext); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "raid-prep-rules.json"), rulesFixture(t), 0600); err != nil {
			t.Fatal(err)
		}
		if tag := raidrules.HostedRulesETag(dir); tag != "" {
			t.Fatalf("control: the cache is used (tag %s)", tag)
		}
		return dir
	}
	check := func(t *testing.T, got string) {
		t.Helper()
		if strings.Contains(got, "kept the cached copy") {
			t.Errorf("log %q says the cached copy was kept", got)
		}
		if !strings.Contains(got, "the built-in rules score") {
			t.Errorf("log %q, want it to say the built-in rules score", got)
		}
	}
	t.Run("offline", func(t *testing.T) {
		logs := captureLog(t)
		dir := unusable(t)
		offline := newHostedSite(t, func(_ http.ResponseWriter, _ *http.Request) {})
		url := offline.URL
		offline.Close()
		if status := refreshHostedRules(context.Background(), hostedClient(t, url, true), dir, hostedTestBudget); status != "" {
			t.Fatalf("status %q", status)
		}
		check(t, logs.String())
	})
	t.Run("store failed", func(t *testing.T) {
		logs := captureLog(t)
		dir := unusable(t)
		old := storeHostedRules
		storeHostedRules = func(string, []byte) (int64, error) { return 0, errors.New("the file is in use") }
		t.Cleanup(func() { storeHostedRules = old })
		body := rulesRevision(t, "4")
		site := newHostedSite(t, serveSnapshot(body, hostedTag(body)))
		if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget); status != "" {
			t.Fatalf("status %q", status)
		}
		check(t, logs.String())
		assertNoSecrets(t, site.URL, logs.String())
	})
}

// A save that fails with a usable cache keeps it, and says so: the store
// never replaces what the manifest commits before its own commit.
func TestHostedRulesSaysKeptForAUsableCacheAfterAFailedSave(t *testing.T) {
	logs := captureLog(t)
	dir, _ := goodRulesCache(t)
	old := storeHostedRules
	storeHostedRules = func(string, []byte) (int64, error) { return 0, errors.New("the file is in use") }
	t.Cleanup(func() { storeHostedRules = old })
	body := rulesRevision(t, "4")
	site := newHostedSite(t, serveSnapshot(body, hostedTag(body)))
	if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if want := "hosted raid rules: could not save the download; kept the cached copy"; !strings.Contains(logs.String(), want) {
		t.Errorf("log %q, want %q", logs.String(), want)
	}
	assertNoSecrets(t, site.URL, logs.String())
}
