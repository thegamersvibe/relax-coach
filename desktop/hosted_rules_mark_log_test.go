package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A valid download that is saved while the site's earlier withdrawal cannot be
// lifted says what happened: the new copy is saved, the withdrawal stays, and
// the built-in rules score this start; never "kept the cached copy" (review of
// #130, round 4, finding 3).
func TestHostedRulesLogsAWithdrawalItCannotLift(t *testing.T) {
	logs := captureLog(t)
	dir, _ := goodRulesCache(t)
	mark := filepath.Join(filepath.Dir(dir), filepath.Base(dir)+".withdrawn")
	if err := os.Mkdir(mark, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mark, "x"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	body := rulesRevision(t, "4")
	site := newHostedSite(t, serveSnapshot(body, hostedTag(body)))
	if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, time.Second); status != "" {
		t.Fatalf("status %q", status)
	}
	got := logs.String()
	if strings.Contains(got, "kept the cached copy") {
		t.Fatalf("log %q says the cached copy was kept", got)
	}
	want := "hosted raid rules: saved the download, but the site's earlier withdrawal could not be lifted; the built-in rules score"
	if !strings.Contains(got, want) {
		t.Fatalf("log %q, want %q", got, want)
	}
	assertNoSecrets(t, site.URL, got)
}
