package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// The site's shared golden raid rules document (synthetic, revision 3).
func rulesFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("internal", "raid", "cfg", "testdata", "hosted-rules", "raid-prep-rules-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rulesRevision(t *testing.T, revision string) []byte {
	t.Helper()
	return bytes.Replace(rulesFixture(t), []byte(`"revision": 3`), []byte(`"revision": `+revision), 1)
}

func rulesCacheBytes(t *testing.T, dir string) []byte {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "raid-prep-rules.json"))
	return b
}

func goodRulesCache(t *testing.T) (string, []byte) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "raid-rules")
	b := rulesFixture(t)
	if _, err := raidrules.StoreHostedRules(dir, b); err != nil {
		t.Fatal(err)
	}
	return dir, b
}

func TestHostedRulesValidDownloadIsCachedThenConditional(t *testing.T) {
	body := rulesFixture(t)
	site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/companion/raid-rules" {
			t.Errorf("path %s", r.URL.Path)
		}
		serveSnapshot(body, hostedTag(body))(w, r)
	})
	dir := filepath.Join(t.TempDir(), "raid-rules")
	c := hostedClient(t, site.URL, true)
	if status := refreshHostedRules(context.Background(), c, dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if !bytes.Equal(rulesCacheBytes(t, dir), body) {
		t.Fatal("valid download not cached")
	}
	if status := refreshHostedRules(context.Background(), c, dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if matches, _ := site.seen(); len(matches) != 2 || matches[0] != "" || matches[1] != hostedTag(body) {
		t.Fatalf("If-None-Match %q", matches)
	}
}

// Owner ruling: 404 no_rules means nothing is saved, so the built-in files
// score; a cached document is removed, never kept as a default.
func TestHostedRulesNoRulesClearsTheCache(t *testing.T) {
	logs := captureLog(t)
	dir, _ := goodRulesCache(t)
	site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"no_rules"}`)
	})
	if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget); status != "" {
		t.Fatalf("status %q", status)
	}
	if rulesCacheBytes(t, dir) != nil {
		t.Fatal("cache kept after no_rules")
	}
	if !strings.Contains(logs.String(), "hosted raid rules: none saved on the site; the built-in rules score") {
		t.Fatalf("log %q", logs.String())
	}
	assertNoSecrets(t, site.URL, logs.String())
}

// A download the reader or the app's loader refuses keeps the cache and gives
// one status line naming the revision when it has the revision shape.
func TestHostedRulesRefusedDownloadKeepsTheCache(t *testing.T) {
	for name, tc := range map[string]struct {
		body []byte
		want string
	}{
		"site refusal": {bytes.Replace(rulesRevision(t, "4"), []byte(`"schema": 1`), []byte(`"schema": 2`), 1), "raid rules revision 4 refused"},
		"app refusal": {bytes.Replace(rulesRevision(t, "5"), []byte(`"flask": { "required": true, "only": [900101] }`), []byte(`"flask": { "required": true, "only": [900103] }`), 1),
			"raid rules revision 5 refused"},
		"revision not a positive integer": {bytes.Replace(rulesRevision(t, "0"), []byte(`"schema": 1`), []byte(`"schema": 2`), 1), "raid rules (unknown revision) refused"},
		"not JSON":                        {[]byte("<html>"), "raid rules (unknown revision) refused"},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLog(t)
			dir, good := goodRulesCache(t)
			site := newHostedSite(t, serveSnapshot(tc.body, hostedTag(tc.body)))
			status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget)
			if status != tc.want || !bytes.Equal(rulesCacheBytes(t, dir), good) {
				t.Fatalf("status %q; cache kept=%v", status, bytes.Equal(rulesCacheBytes(t, dir), good))
			}
			assertNoSecrets(t, site.URL, logs.String(), status)
		})
	}
	// A body the transport refuses (its tag names other bytes) is unknown.
	dir, good := goodRulesCache(t)
	site := newHostedSite(t, serveSnapshot(rulesFixture(t), hostedTag([]byte("{}"))))
	if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, true), dir, hostedTestBudget); status != "raid rules (unknown revision) refused" || !bytes.Equal(rulesCacheBytes(t, dir), good) {
		t.Fatalf("transport refusal: %q", status)
	}
}

// Every other answer keeps the cache quietly (one log line), a 401 included,
// and never unlinks the app.
func TestHostedRulesQuietOutcomesKeepTheCacheAndTheLink(t *testing.T) {
	for _, tc := range []struct {
		name, media, body, log string
		status                 int
	}{
		{"server error", "application/json", `{"error":"server_error"}`, "(server_error 500)", 500},
		{"not member", "application/json", `{"error":"not_member"}`, "(not_member 403)", 403},
		{"revoked", "application/json", `{"error":"revoked"}`, "(revoked 401)", 401},
		{"html 404", "text/html", `<html>missing</html>`, "(unexpected_response 404)", 404},
		{"other 404", "application/json", `{"error":"not_found"}`, "(not_found 404)", 404},
		// Only a 404 says nothing is saved; no_rules on any other status is a failure.
		{"no_rules not on a 404", "application/json", `{"error":"no_rules"}`, "(no_rules 500)", 500},
		{"no_rules on a 403", "application/json", `{"error":"no_rules"}`, "(no_rules 403)", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLog(t)
			dir, good := goodRulesCache(t)
			site := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.media)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			c := hostedClient(t, site.URL, true)
			if status := refreshHostedRules(context.Background(), c, dir, hostedTestBudget); status != "" || !bytes.Equal(rulesCacheBytes(t, dir), good) {
				t.Fatalf("status %q; cache kept=%v", status, bytes.Equal(rulesCacheBytes(t, dir), good))
			}
			if !c.Linked() {
				t.Fatal("unlinked")
			}
			if !strings.Contains(logs.String(), "hosted raid rules: kept the cached copy "+tc.log) {
				t.Fatalf("log %q", logs.String())
			}
			assertNoSecrets(t, site.URL, logs.String())
		})
	}
}

func TestHostedRulesOfflineHangingAndUnlinked(t *testing.T) {
	captureLog(t)
	dir, good := goodRulesCache(t)
	offline := newHostedSite(t, func(http.ResponseWriter, *http.Request) {})
	url := offline.URL
	offline.Close()
	if status := refreshHostedRules(context.Background(), hostedClient(t, url, true), dir, hostedTestBudget); status != "" || !bytes.Equal(rulesCacheBytes(t, dir), good) {
		t.Fatalf("offline: %q", status)
	}
	release := make(chan struct{})
	hanging := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	start := time.Now()
	if status := refreshHostedRules(context.Background(), hostedClient(t, hanging.URL, true), dir, 150*time.Millisecond); status != "" || time.Since(start) > 2*time.Second {
		t.Fatalf("hanging: %q after %v", status, time.Since(start))
	}
	site := newHostedSite(t, serveSnapshot(rulesFixture(t), hostedTag(rulesFixture(t))))
	if status := refreshHostedRules(context.Background(), hostedClient(t, site.URL, false), dir, hostedTestBudget); status != "" || site.hits.Load() != 0 {
		t.Fatalf("unlinked: %q, %d requests", status, site.hits.Load())
	}
	if refreshHostedRules(context.Background(), nil, dir, hostedTestBudget) != "" {
		t.Fatal("nil source")
	}
}

func TestHostedRulesRefusedStatusShowsOnlyARevision(t *testing.T) {
	captureLog(t)
	for revision, want := range map[string]string{
		`7`:                  "raid rules revision 7 refused",
		`9007199254740991`:   "raid rules revision 9007199254740991 refused",
		`0`:                  "raid rules (unknown revision) refused",
		`-1`:                 "raid rules (unknown revision) refused",
		`7.0`:                "raid rules (unknown revision) refused",
		`"7"`:                "raid rules (unknown revision) refused",
		`90071992547409910`:  "raid rules (unknown revision) refused",
		`9007199254740992`:   "raid rules (unknown revision) refused",
		`"7 open a link"`:    "raid rules (unknown revision) refused",
		`null`:               "raid rules (unknown revision) refused",
		`1e3`:                "raid rules (unknown revision) refused",
		`"https://site.inv"`: "raid rules (unknown revision) refused",
	} {
		if got := refusedRules(t.TempDir(), []byte(`{"schema":1,"revision":`+revision+`}`)); got != want {
			t.Errorf("revision %s: %q, want %q", revision, got, want)
		}
	}
}

// Both start-up lines share the guild upload status line.
func TestStartupStatusLineJoinsBaselineAndRules(t *testing.T) {
	baseline, rules := startupBaselineStatus, startupRulesStatus
	t.Cleanup(func() { startupBaselineStatus, startupRulesStatus = baseline, rules })
	for _, tc := range []struct{ baseline, rules, want string }{
		{"", "", ""},
		{"baseline 2026-12-08.1 refused", "", "baseline 2026-12-08.1 refused"},
		{"", "raid rules revision 4 refused", "raid rules revision 4 refused; using the built-in rules"},
		{"baseline 2026-12-08.1 refused", "raid rules revision 4 refused", "baseline 2026-12-08.1 refused; raid rules revision 4 refused; using the built-in rules"},
	} {
		startupBaselineStatus, startupRulesStatus = tc.baseline, tc.rules
		if got := startupStatusLine(cfg.RulesSource{}); got != tc.want {
			t.Errorf("%q", got)
		}
	}
	src, err := os.ReadFile("native_bridge.go")
	if err != nil || !strings.Contains(string(src), "return startupStatusLine(rules.RulesSource())") {
		t.Fatal("the upload status line does not show the start-up lines")
	}
}

// Owner ruling: a refused download keeps the older cached revision scoring,
// and the status line says which rules score: the cached revision the app
// loaded (its real number, never the refused one minus one), or the built-in
// rules when there is no usable cache.
func TestStartupStatusLineNamesTheRulesInUse(t *testing.T) {
	baseline, rules := startupBaselineStatus, startupRulesStatus
	t.Cleanup(func() { startupBaselineStatus, startupRulesStatus = baseline, rules })
	captureLog(t)
	dir := filepath.Join(t.TempDir(), "raid-rules")
	if _, err := raidrules.StoreHostedRules(dir, rulesRevision(t, "2")); err != nil {
		t.Fatal(err)
	}
	refused := bytes.Replace(rulesRevision(t, "9"), []byte(`"schema": 1`), []byte(`"schema": 2`), 1)
	site := newHostedSite(t, serveSnapshot(refused, hostedTag(refused)))
	startupBaselineStatus = ""
	startupRulesStatus = refreshHostedRules(context.Background(), unhurried{hostedClient(t, site.URL, true)}, dir, hostedTestBudget)
	// The cache is what the app then loads and scores with.
	loaded, err := cfg.LoadHostedFS(os.DirFS(filepath.Join("..", "rules", "raid")), rulesCacheBytes(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := startupStatusLine(loaded.RulesSource()), "raid rules revision 9 refused; using revision 2"; got != want {
		t.Fatalf("status %q, want %q", got, want)
	}
	if got, want := startupStatusLine(cfg.RulesSource{}), "raid rules revision 9 refused; using the built-in rules"; got != want {
		t.Fatalf("no cache: status %q, want %q", got, want)
	}
	startupRulesStatus = "raid rules (unknown revision) refused"
	if got, want := startupStatusLine(loaded.RulesSource()), "raid rules (unknown revision) refused; using revision 2"; got != want {
		t.Fatalf("unknown revision: status %q, want %q", got, want)
	}
	startupRulesStatus = ""
	if got := startupStatusLine(loaded.RulesSource()); got != "" {
		t.Fatalf("no refusal: status %q", got)
	}
}

// The guild upload line names the rules of the config the app loaded for
// scoring, the same config the raid page uses. It never blocks start.
func TestStartupStatusLineUsesTheScoringConfig(t *testing.T) {
	baseline, rules := startupBaselineStatus, startupRulesStatus
	t.Cleanup(func() { startupBaselineStatus, startupRulesStatus = baseline, rules })
	startupBaselineStatus, startupRulesStatus = "", "raid rules revision 9 refused"
	hosted, err := cfg.LoadHostedFS(os.DirFS(filepath.Join("..", "rules", "raid")), rulesRevision(t, "7"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		c    cfg.Config
		want string
	}{{hosted.Snapshot(), "raid rules revision 9 refused; using revision 7"}, {raidPrepConfig(t), "raid rules revision 9 refused; using the built-in rules"}} {
		c := tc.c
		bridge := newNativeBridge(&App{}, true, nativeServices{raidConfig: func() (cfg.Config, error) { return c, nil }})
		got := bridge.uploadLinkMessage
		bridge.Close()
		if got != tc.want {
			t.Errorf("upload line %q, want %q", got, tc.want)
		}
	}
}

// The rules refresh runs in window mode only, beside the baseline read, and
// is finished before raid rules load.
func TestHostedRulesFetchOnlyInWindowModeBeforeRulesLoad(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	guard := strings.Index(text, "if !*once && !*headless && !*noOpen {\n\t\t// The site's shared snapshot")
	start := strings.Index(text, "rulesDone := startHostedRulesRefresh()")
	wait := strings.Index(text, "rulesDone()")
	baseline := strings.Index(text, "refreshHostedBaselineAtStart()")
	load := strings.Index(text, "_, _ = raidConfig()")
	if guard < 0 || start < guard || baseline < start || wait < baseline || load < wait || strings.Count(text, "startHostedRulesRefresh()") != 1 {
		t.Fatalf("rules refresh order: guard %d start %d baseline %d wait %d load %d", guard, start, baseline, wait, load)
	}
	if end := strings.Index(text[guard:], "\n\t}\n"); end < 0 || guard+end < wait {
		t.Fatal("the rules refresh is not inside the window-mode guard")
	}
}

// Owner ruling: after a refused download the raid page's rules line says
// which rules scored the night (the config's own source), as a sentence
// ("Raid rules revision N refused; using ..."); the status line keeps its
// lowercase wording. The night file is unchanged by the line.
func TestRaidPageNamesTheRulesAfterARefusedDownload(t *testing.T) {
	rules := startupRulesStatus
	t.Cleanup(func() { startupRulesStatus = rules })
	builtIn := raidPrepConfig(t)
	hosted, err := cfg.LoadHostedFS(os.DirFS(filepath.Join("..", "rules", "raid")), rulesRevision(t, "2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, refused, want string
		c                   cfg.Config
	}{
		{"cached revision", "raid rules revision 9 refused", "Raid rules revision 9 refused; using revision 2", hosted.Snapshot()},
		{"no cache", "raid rules revision 9 refused", "Raid rules revision 9 refused; using the built-in rules", builtIn},
		{"no refusal", "", "", hosted.Snapshot()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			startupRulesStatus = ""
			quiet, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, tc.c)
			if err != nil {
				t.Fatal(err)
			}
			startupRulesStatus = tc.refused
			p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, tc.c)
			if err != nil {
				t.Fatal(err)
			}
			if p.RulesRefused != tc.want {
				t.Fatalf("rules line %q, want %q", p.RulesRefused, tc.want)
			}
			if !bytes.Equal(p.NightFile.Bytes, quiet.NightFile.Bytes) {
				t.Fatal("the refusal line changed the night file")
			}
			body, err := renderRaidBody(p)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && !strings.Contains(body, "<p>"+tc.want+"</p>") {
				t.Fatalf("page does not show %q", tc.want)
			}
			if tc.want == "" && strings.Contains(body, "refused") {
				t.Fatal("page shows a refusal with none")
			}
		})
	}
}

// Owner ruling: the night records which rules scored it. The built-in files
// keep the scoring version; officers' rules add +rules.<revision>.
func TestRaidPageRecordsTheRulesSource(t *testing.T) {
	builtIn := raidPrepConfig(t)
	hosted, err := cfg.LoadHostedFS(os.DirFS(filepath.Join("..", "rules", "raid")), rulesFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		c    cfg.Config
		want string
	}{{builtIn, builtIn.Scoring.Version}, {hosted.Snapshot(), builtIn.Scoring.Version + "+rules.3"}} {
		p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, tc.c)
		if err != nil {
			t.Fatal(err)
		}
		var night struct {
			ConfigVersion string `json:"configVersion"`
		}
		if err := json.Unmarshal(p.NightFile.Bytes, &night); err != nil {
			t.Fatal(err)
		}
		if p.ConfigVersion != tc.want || night.ConfigVersion != tc.want {
			t.Errorf("page %q night %q, want %q", p.ConfigVersion, night.ConfigVersion, tc.want)
		}
	}
}

// withdrawnSiteEnv and withdrawnHomeEnv make a re-run of this test binary one
// start of the app: the rules refresh against that site, then the real raid
// config load, with that folder as the user config folder. With
// withdrawnReopenEnv set, the app data folder takes files again between the
// refresh and the config load of that start.
const (
	withdrawnSiteEnv   = "COACH_TEST_WITHDRAWN_RULES_SITE"
	withdrawnHomeEnv   = "COACH_TEST_WITHDRAWN_RULES_HOME"
	withdrawnReopenEnv = "COACH_TEST_WITHDRAWN_RULES_REOPEN"
)

var withdrawnScores = regexp.MustCompile(`withdrawn-start: scores (\S+)`)

// Owner ruling: after a confirmed 404 no_rules the cached rules never score
// again, even when the cache cannot be deleted (an AV lock, a read-only
// folder). That start and a later one with the site unreachable both score
// with the built-in rules; a new revision stored later scores again.
func TestHostedRulesNoRulesNeverScoresAWithdrawnCache(t *testing.T) {
	if site := os.Getenv(withdrawnSiteEnv); site != "" {
		home := os.Getenv(withdrawnHomeEnv)
		for _, name := range []string{"XDG_CONFIG_HOME", "APPDATA", "HOME"} {
			t.Setenv(name, home)
		}
		dir, err := raidrules.HostedRulesDir()
		if err != nil {
			t.Fatal(err)
		}
		captureLog(t)
		refreshHostedRules(context.Background(), hostedClient(t, site, true), dir, hostedTestBudget)
		if os.Getenv(withdrawnReopenEnv) != "" {
			if err := os.Chmod(filepath.Dir(dir), 0700); err != nil {
				t.Fatal(err)
			}
		}
		c, err := raidConfig()
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("withdrawn-start: scores %s\n", c.ConfigVersion())
		return
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot delete from")
	}
	home := t.TempDir()
	for _, name := range []string{"XDG_CONFIG_HOME", "APPDATA", "HOME"} {
		t.Setenv(name, home)
	}
	dir, err := raidrules.HostedRulesDir()
	if err != nil {
		t.Fatal(err)
	}
	cached := rulesFixture(t)
	if _, err := raidrules.StoreHostedRules(dir, cached); err != nil {
		t.Fatal(err)
	}
	shipped := raidPrepConfig(t)
	builtIn := shipped.ConfigVersion()
	start := func(step, site, want string, env ...string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestHostedRulesNoRulesNeverScoresAWithdrawnCache$", "-test.count=1")
		cmd.Env = append(os.Environ(), withdrawnSiteEnv+"="+site, withdrawnHomeEnv+"="+home)
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		m := withdrawnScores.FindSubmatch(out)
		if err != nil || m == nil {
			t.Fatalf("%s: start failed: %v\n%s", step, err, out)
		}
		if string(m[1]) != want {
			t.Fatalf("%s: scores %s, want %s", step, m[1], want)
		}
	}
	// The cache scores while the site has it (control).
	same := newHostedSite(t, serveSnapshot(cached, hostedTag(cached)))
	start("cached revision", same.URL, builtIn+"+rules.3")
	noRules := newHostedSite(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"no_rules"}`)
	})
	offline := newHostedSite(t, func(http.ResponseWriter, *http.Request) {})
	offline.Close()
	// The cache cannot be deleted: its folder is read-only. The app data
	// folder is read-only too at first, so no mark can be saved either.
	appData := filepath.Dir(dir)
	chmod := func(mode os.FileMode, paths ...string) {
		t.Helper()
		for _, path := range paths {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(func() { _ = os.Chmod(appData, 0700); _ = os.Chmod(dir, 0700) })
	chmod(0500, dir, appData)
	start("no_rules, nothing writable", noRules.URL, builtIn)
	// One 404, then a fresh start with the site unreachable: no mark could
	// be saved, so nothing on disk says the cache was withdrawn. A cache
	// whose withdrawal could not be recorded is not trusted.
	start("fresh start offline, nothing writable", offline.URL, builtIn)
	if tag := raidrules.HostedRulesETag(dir); tag != "" {
		t.Fatalf("a cache whose withdrawal could not be recorded sends the tag %s", tag)
	}
	// One 404 with nothing writable, then the app data folder takes files
	// again before the raid config loads in that same start: nothing on disk
	// records the withdrawal, so only this process's own mark keeps the cache
	// from scoring (#174).
	start("no_rules, app data writable again in the same start", noRules.URL, builtIn, withdrawnReopenEnv+"=1")
	if _, err := os.Lstat(filepath.Join(appData, filepath.Base(dir)+".withdrawn")); !os.IsNotExist(err) {
		t.Fatalf("a withdrawal mark was saved while the app data folder was read-only: %v", err)
	}
	chmod(0700, appData)
	start("no_rules", noRules.URL, builtIn)
	if !bytes.Equal(rulesCacheBytes(t, dir), cached) {
		t.Fatal("the cache was deleted: the locked delete was not exercised")
	}
	start("later start, site unreachable", offline.URL, builtIn)
	if tag := raidrules.HostedRulesETag(dir); tag != "" {
		t.Fatalf("a withdrawn cache sends the tag %s", tag)
	}
	// The site publishes a new revision: it is stored and scores, also on a
	// later start without the site.
	chmod(0700, dir)
	next := rulesRevision(t, "4")
	published := newHostedSite(t, serveSnapshot(next, hostedTag(next)))
	start("new revision", published.URL, builtIn+"+rules.4")
	start("after the new revision, site unreachable", offline.URL, builtIn+"+rules.4")
	// The same within one process: a cache that cannot be removed loses its
	// tag at once, and a stored document lifts the mark.
	chmod(0500, dir)
	if err := raidrules.ClearHostedRules(dir); err == nil || raidrules.HostedRulesETag(dir) != "" {
		t.Fatalf("in process: clear %v, tag %q", err, raidrules.HostedRulesETag(dir))
	}
	chmod(0700, dir)
	if _, err := raidrules.StoreHostedRules(dir, next); err != nil || raidrules.HostedRulesETag(dir) != hostedTag(next) {
		t.Fatalf("in process: store %v, tag %q", err, raidrules.HostedRulesETag(dir))
	}
}
