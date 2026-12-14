package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// Review round 3 blocker 2: a store that failed after it replaced part of the
// cache never says the cached copy was kept; it says the cached copy is not
// used until the next download.
func TestHostedRulesLogsACacheItCouldNotKeep(t *testing.T) {
	logs := captureLog(t)
	dir, _ := goodRulesCache(t)
	old := storeHostedRules
	storeHostedRules = func(string, []byte) (int64, error) {
		return 0, fmt.Errorf("%w: the file is in use", raidrules.ErrHostedRulesNotKept)
	}
	t.Cleanup(func() { storeHostedRules = old })
	body := rulesRevision(t, "4")
	site := newHostedSite(t, serveSnapshot(body, hostedTag(body)))
	if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, time.Second); status != "" {
		t.Fatalf("status %q", status)
	}
	got := logs.String()
	if strings.Contains(got, "kept the cached copy") {
		t.Errorf("log %q says the cached copy was kept", got)
	}
	want := "hosted raid rules: could not save the download, and the cached copy is not used until the next download; the built-in rules score"
	if !strings.Contains(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	assertNoSecrets(t, site.URL, got)
}
