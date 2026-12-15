package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Follow-up to review round 4: a refused download logs "kept the cached copy"
// only when a cached copy scores; with nothing cached it says the built-in
// rules score.
func TestHostedRulesRefusalLogSaysWhatScores(t *testing.T) {
	refused := bytes.Replace(rulesRevision(t, "4"), []byte(`"schema": 1`), []byte(`"schema": 2`), 1)
	for name, tc := range map[string]struct {
		dir  func(t *testing.T) string
		want string
		not  string
	}{
		"cached copy": {func(t *testing.T) string { d, _ := goodRulesCache(t); return d },
			"hosted raid rules revision 4 refused; kept the cached copy", "built-in"},
		"nothing cached": {func(t *testing.T) string { return filepath.Join(t.TempDir(), "raid-rules") },
			"hosted raid rules revision 4 refused; no cached copy is used; the built-in rules score", "kept the cached copy"},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLog(t)
			dir := tc.dir(t)
			site := newHostedSite(t, serveSnapshot(refused, hostedTag(refused)))
			if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, time.Second); status != "raid rules revision 4 refused" {
				t.Fatalf("status %q", status)
			}
			if got := logs.String(); !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
				t.Errorf("log %q, want %q and never %q", got, tc.want, tc.not)
			}
			assertNoSecrets(t, site.URL, logs.String())
		})
	}
}
