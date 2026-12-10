package raidworker

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// "unchanged" is accepted only when it names exactly the cached document:
// the same revision (rules) or version (baseline) and the same sha256. Any
// other cached document is not a stand-in for the current one.
func TestScoreConfigUnchangedOnlyForTheCachedDocument(t *testing.T) {
	rulesSHA, baselineSHA := sum(fixtureBytes(t, "rules-body.json")), sum(fixtureBytes(t, "baseline-body.json"))
	otherSHA := strings.Repeat("a", 64)
	cachedRules := &configDoc{Revision: 7, SHA256: rulesSHA, Body: fixtureBytes(t, "rules-body.json")}
	cachedBaseline := &configDoc{Version: "2026-01-02.1", SHA256: baselineSHA, Body: fixtureBytes(t, "baseline-body.json")}
	rulesDoc := func(revision, sha string) string {
		return `{"revision":` + revision + `,"sha256":"` + sha + `","unchanged":true}`
	}
	baselineDoc := func(version, sha string) string {
		return `{"version":"` + version + `","sha256":"` + sha + `","unchanged":true}`
	}
	// Control: the exact cached pair is answered with the cached copies.
	r, b, err := decodeScoreConfig([]byte(`{"rules":`+rulesDoc("7", rulesSHA)+`,"baseline":`+baselineDoc("2026-01-02.1", baselineSHA)+`}`), cachedRules, cachedBaseline)
	if err != nil || r != cachedRules || b != cachedBaseline {
		t.Fatalf("exact unchanged pair: %v %v %v", r, b, err)
	}
	for name, reply := range map[string]string{
		"rules_other_revision":    `{"rules":` + rulesDoc("8", rulesSHA) + `,"baseline":null}`,
		"rules_other_sha":         `{"rules":` + rulesDoc("7", otherSHA) + `,"baseline":null}`,
		"baseline_other_version":  `{"rules":null,"baseline":` + baselineDoc("2026-01-02.2", baselineSHA) + `}`,
		"baseline_other_sha":      `{"rules":null,"baseline":` + baselineDoc("2026-01-02.1", otherSHA) + `}`,
		"rules_unchanged_nocache": `{"rules":` + rulesDoc("7", rulesSHA) + `,"baseline":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			cr := cachedRules
			if name == "rules_unchanged_nocache" {
				cr = nil
			}
			if r, b, err := decodeScoreConfig([]byte(reply), cr, cachedBaseline); err != ErrProtocol {
				t.Fatalf("accepted unchanged for a document the worker does not hold: %v %v %v", r, b, err)
			}
		})
	}
	// End to end: the cache holds rules revision 6; a site answering
	// "unchanged" for revision 7 is a protocol error, the night is deferred
	// and nothing is scored with revision 6.
	sc := &fakeScoreConfig{status: 200, reply: fixtureBytes(t, "response-unchanged.json")}
	f, c := scoreConfigSite(t, sc)
	dir := filepath.Join(c.StateDir, scoreConfigDir)
	old := bytes.Replace(fixtureBytes(t, "rules-body.json"), []byte(`"revision": 7,`), []byte(`"revision": 6,`), 1)
	if bytes.Equal(old, fixtureBytes(t, "rules-body.json")) {
		t.Fatal("fixture: no revision 7 in the rules body")
	}
	if err := os.MkdirAll(c.StateDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := storeConfigCache(dir, rulesCacheName, &configDoc{Revision: 6, SHA256: sum(old), Body: old}, true); err != nil {
		t.Fatal(err)
	}
	if err := storeConfigCache(dir, baselineCacheName, cachedBaseline, false); err != nil {
		t.Fatal(err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if err == nil || s.Merged != 0 || f.starts != 0 || len(s.Failures) != 1 || s.Failures[0].Reason != ErrProtocol.Error() {
		t.Fatalf("unchanged for another revision was accepted: %+v err=%v starts=%d", s, err, f.starts)
	}
}

// A refused hosted baseline gives role baselines only: a
// baseline-forever.json in RAID_WORKER_RULES_DIR is hidden as well, never
// used in its place.
func TestScoreConfigRefusedBaselineHidesRulesDirBaseline(t *testing.T) {
	good := fixtureBytes(t, "baseline-body.json")
	rulesDir := t.TempDir()
	names, err := filepath.Glob("../../../rules/raid/*.json")
	if err != nil || len(names) == 0 {
		t.Fatal("rules", err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(rulesDir, filepath.Base(name)), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(rulesDir, foreverFileName), good, 0600); err != nil {
		t.Fatal(err)
	}
	// Control: with no site baseline, the rules dir's own baseline scores, so
	// the planted file is one the loader uses.
	t.Run("no_site_baseline_uses_rules_dir", func(t *testing.T) {
		sc := fixtureConfig(t)
		sc.baseline = nil
		f, c := scoreConfigSite(t, sc)
		c.RulesDir = rulesDir
		s := runMerged(t, f, c)
		if !bytes.Contains(f.workerNight(t), []byte("external:forever-logs")) {
			t.Fatal("fixture: the rules dir's baseline is not used")
		}
		wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "rules_dir", Notes: []string{"no_site_baseline"}})
	})
	for name, doc := range map[string]*siteDoc{
		"loader_refuses":   {"2026-01-02.1", bytes.Replace(good, []byte(`"schema"`), []byte(`"schemaX"`), 1)},
		"version_mismatch": {"2026-01-03.1", good},
	} {
		t.Run(name, func(t *testing.T) {
			sc := fixtureConfig(t)
			sc.baseline = doc
			f, c := scoreConfigSite(t, sc)
			c.RulesDir = rulesDir
			s := runMerged(t, f, c)
			got := f.workerNight(t)
			want := appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, nil))
			if !bytes.Equal(got, want) || bytes.Contains(got, []byte("external:forever-logs")) {
				t.Fatalf("refused baseline: the rules dir's baseline scored:\n%.400s", got)
			}
			wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "role", Notes: []string{"baseline_refused:" + doc.id.(string)}})
		})
	}
}

// 429 is the site asking for a later call, as 5xx: retry_required, the
// night deferred, not a protocol error.
func TestScoreConfigTooManyRequestsIsRetry(t *testing.T) {
	reply := []byte(`{"error":"rate_limited"}`)
	f, c := scoreConfigSite(t, &fakeScoreConfig{status: 429, reply: reply})
	if _, _, err := newClient(c, testToken).fetchScoreConfig(context.Background(), nil, nil); err != ErrRetry {
		t.Fatalf("fetch: %v, want %v", err, ErrRetry)
	}
	f, c = scoreConfigSite(t, &fakeScoreConfig{status: 429, reply: reply})
	s, err := Run(context.Background(), c, io.Discard)
	if err == nil || s.Merged != 0 || f.starts != 0 || len(s.Failures) != 1 || s.Failures[0].Reason != ErrRetry.Error() {
		t.Fatalf("429: %+v err=%v, want the night deferred with %v", s, err, ErrRetry)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// The reply is read up to its cap plus one byte: a reply of exactly the cap
// is decoded, one byte more is refused, and a far longer one is not read
// past cap+1.
func TestScoreConfigReplyCap(t *testing.T) {
	valid := []byte(`{"rules":null,"baseline":null}`)
	padded := func(n int64) []byte {
		return append(cloneBytes(valid), bytes.Repeat([]byte(" "), int(n-int64(len(valid))))...)
	}
	for name, tc := range map[string]struct {
		reply []byte
		want  error
	}{
		"at_cap":       {padded(scoreConfigReplyMax), nil},
		"one_over_cap": {padded(scoreConfigReplyMax + 1), ErrProtocol},
		"far_over_cap": {padded(scoreConfigReplyMax + 8192), ErrProtocol},
	} {
		t.Run(name, func(t *testing.T) {
			body := &countingReader{r: bytes.NewReader(tc.reply)}
			cl := newClient(Config{SiteURL: "http://127.0.0.1:1", RequestTimeout: time.Minute}, testToken)
			cl.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(body), Request: r}, nil
			})}
			r, b, err := cl.fetchScoreConfig(context.Background(), nil, nil)
			if err != tc.want || r != nil || b != nil {
				t.Fatalf("reply of %d bytes (cap %d): %v %v %v, want %v", len(tc.reply), scoreConfigReplyMax, r, b, err, tc.want)
			}
			if limit := scoreConfigReplyMax + 1; body.n > limit {
				t.Fatalf("read %d bytes of the reply, cap+1 is %d", body.n, limit)
			}
		})
	}
}

func cloneBytes(b []byte) []byte { return append([]byte(nil), b...) }

// A damaged cache is ignored: not named in have, the body downloaded again,
// the cache rewritten intact, the night scored; never a failure.
func TestScoreConfigCorruptCacheRedownloads(t *testing.T) {
	baselineBody := fixtureBytes(t, "baseline-body.json")
	for name, files := range map[string]map[string][]byte{
		"not_json": {rulesCacheName: []byte("{not json"), baselineCacheName: []byte{0, 1, 2}},
		// Well formed, but the sha256 is not the body's.
		"sha_mismatch": {
			rulesCacheName:    []byte(`{"revision":7,"sha256":"` + sum(baselineBody) + `","body":"{}"}`),
			baselineCacheName: []byte(`{"version":"2026-01-02.1","sha256":"` + strings.Repeat("0", 64) + `","body":"{}"}`),
		},
		"truncated": {rulesCacheName: []byte(`{"revision":7,"sha256":"`), baselineCacheName: nil},
	} {
		t.Run(name, func(t *testing.T) {
			sc := fixtureConfig(t)
			f, c := scoreConfigSite(t, sc)
			dir := filepath.Join(c.StateDir, scoreConfigDir)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for file, b := range files {
				if b == nil {
					continue
				}
				if err := os.WriteFile(filepath.Join(dir, file), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := runMerged(t, f, c)
			if !jsonEqual(t, f.configRequests[0], fixtureBytes(t, "request-empty.json")) {
				t.Fatalf("damaged cache named in the request: %s", f.configRequests[0])
			}
			if f.configBodies != 2 {
				t.Fatalf("downloads=%d, want 2", f.configBodies)
			}
			if want := appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, sc.baseline.body)); !bytes.Equal(f.workerNight(t), want) {
				t.Fatal("night not scored with the downloaded documents")
			}
			wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1"})
			if r := readConfigCache(dir, rulesCacheName, true); r == nil || r.Revision != 7 || !bytes.Equal(r.Body, sc.rules.body) {
				t.Fatalf("rules cache not rewritten: %+v", r)
			}
			if b := readConfigCache(dir, baselineCacheName, false); b == nil || b.Version != "2026-01-02.1" || !bytes.Equal(b.Body, sc.baseline.body) {
				t.Fatalf("baseline cache not rewritten: %+v", b)
			}
		})
	}
}

// A cache that cannot be written does not stop the run: the night is scored
// with the documents just fetched, and the summary notes which cache failed.
func TestScoreConfigCacheWriteFailureScoresFetched(t *testing.T) {
	for name, tc := range map[string]struct {
		block func(t *testing.T, dir string)
		notes []string
	}{
		// rules.json is a non-empty directory: a file cannot replace it.
		"rules_file_blocked": {func(t *testing.T, dir string) {
			if err := os.MkdirAll(filepath.Join(dir, rulesCacheName, "x"), 0700); err != nil {
				t.Fatal(err)
			}
		}, []string{"cache_write_failed:rules"}},
		// score-config is a file: the cache directory cannot be made.
		"cache_dir_blocked": {func(t *testing.T, dir string) {
			if err := os.WriteFile(dir, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		}, []string{"cache_write_failed:rules", "cache_write_failed:baseline"}},
	} {
		t.Run(name, func(t *testing.T) {
			sc := fixtureConfig(t)
			f, c := scoreConfigSite(t, sc)
			if err := os.MkdirAll(c.StateDir, 0700); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(c.StateDir, scoreConfigDir)
			tc.block(t, dir)
			s := runMerged(t, f, c)
			if want := appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, sc.baseline.body)); !bytes.Equal(f.workerNight(t), want) {
				t.Fatal("night not scored with the fetched documents")
			}
			wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1", Notes: tc.notes})
		})
	}
}
