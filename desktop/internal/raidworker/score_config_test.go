package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// The frozen score_config contract shared with the site (S-B) lives in
// testdata/score-config: the reply fixtures and the exact body bytes inside
// them. The bodies are synthetic: the cfg test rules document at revision 7
// with a ticked flask card and enchant slots off, and the cfg synthetic
// foreverlogs snapshot.
const scoreFixtures = "testdata/score-config/"

func fixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(scoreFixtures + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// siteDoc is one document the fake site holds: id is the revision (int64)
// for rules, the version (string) for the baseline; the sha256 is always
// recomputed over body, as the site does.
type siteDoc struct {
	id   any
	body []byte
}

type fakeScoreConfig struct {
	rules, baseline *siteDoc
	// status/reply, when status is set, answer every call instead.
	status int
	reply  []byte
	// hang holds every reply until the worker gives up on it.
	hang bool
}

func (f *fakeSite) serveScoreConfig(w http.ResponseWriter, r *http.Request) {
	f.configCalls++
	raw, _ := io.ReadAll(r.Body)
	f.configRequests = append(f.configRequests, raw)
	f.configReaders = append(f.configReaders, strings.Join(r.Header.Values("X-Raid-Rules-Reader"), "|"))
	sc := f.scoreConfig
	if sc == nil {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(404)
		_, _ = w.Write([]byte("<!DOCTYPE html><title>404: This page could not be found.</title>"))
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if sc.hang {
		<-r.Context().Done()
		return
	}
	if sc.status != 0 {
		w.WriteHeader(sc.status)
		_, _ = w.Write(sc.reply)
		return
	}
	var req struct {
		Have struct {
			Rules    map[string]any `json:"rules"`
			Baseline map[string]any `json:"baseline"`
		} `json:"have"`
	}
	if json.Unmarshal(raw, &req) != nil {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"invalid_control"}`))
		return
	}
	doc := func(d *siteDoc, idKey string, have map[string]any) any {
		if d == nil {
			return nil
		}
		id := d.id
		if n, ok := id.(int64); ok {
			id = float64(n) // as have decodes it
		}
		out := map[string]any{idKey: d.id, "sha256": sum(d.body)}
		if have != nil && have[idKey] == id && have["sha256"] == sum(d.body) {
			out["unchanged"] = true
			return out
		}
		f.configBodies++
		out["body"] = string(d.body)
		return out
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"rules": doc(sc.rules, "revision", req.Have.Rules), "baseline": doc(sc.baseline, "version", req.Have.Baseline)})
}

// scoreConfigSite is one merge-ready night whose single source is a raid kill
// of encounter 3062 with a holy priest: the night carries the external hps
// baseline when a snapshot is loaded, and the officers' rules (enchants off)
// change its preparation coverage, so both documents show in its bytes.
func scoreConfigSite(t *testing.T, sc *fakeScoreConfig) (*fakeSite, Config) {
	t.Helper()
	raw := workerAbsorbLog(t, rules(t), 0)
	// A merge takes two sources: the same night, once with a later session.
	f := newFakeSite(t, raw, withNextSession(t, raw))
	f.scoreConfig = sc
	return f, pipelineMergeConfig(t, f)
}

// fixtureConfig is the site holding the frozen fixture's two documents.
func fixtureConfig(t *testing.T) *fakeScoreConfig {
	return &fakeScoreConfig{rules: &siteDoc{int64(7), fixtureBytes(t, "rules-body.json")}, baseline: &siteDoc{"2026-01-02.1", fixtureBytes(t, "baseline-body.json")}}
}

// appConfig is the app's own path for the same documents, independent of the
// worker's code: a copy of rules/raid with the snapshot written as
// baseline-forever.json (as the app reads its hosted baseline cache), loaded
// by cfg.Load, or by cfg.LoadHostedFS with the rules bytes laid over it (the
// app's hosted overlay, raidrules.loadWithRules).
func appConfig(t *testing.T, rulesDoc, baseline []byte) cfg.Config {
	t.Helper()
	dir := t.TempDir()
	names, err := filepath.Glob("../../../rules/raid/*.json")
	if err != nil || len(names) == 0 {
		t.Fatal("rules", err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, filepath.Base(name)), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if baseline != nil {
		if err = os.WriteFile(filepath.Join(dir, "baseline-forever.json"), baseline, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var c *cfg.Config
	if rulesDoc != nil {
		c, err = cfg.LoadHostedFS(os.DirFS(dir), rulesDoc)
	} else {
		c, err = cfg.Load(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// appNight is the app pipeline's night file for raw under c.
func appNight(t *testing.T, raw []byte, c cfg.Config) []byte {
	t.Helper()
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nights {
		if n.Status == pipeline.StatusPublished {
			return n.File.Bytes
		}
	}
	t.Fatal("the app pipeline published no night")
	return nil
}

// workerNight is the night file the worker uploaded.
func (f *fakeSite) workerNight(t *testing.T) []byte {
	t.Helper()
	f.mu.Lock()
	b := f.blobs["/put/draft/read"]
	f.mu.Unlock()
	if b == nil {
		t.Fatal("the worker uploaded no night")
	}
	return gunzipAll(t, b)
}

// withoutLabels is a night document without its config label and hash, so
// two nights compare by their scores alone.
func withoutLabels(t *testing.T, night []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(night, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "configVersion")
	delete(m, "contentHash")
	return m
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		t.Fatalf("not JSON: %s / %s", a, b)
	}
	return reflect.DeepEqual(x, y)
}

func runMerged(t *testing.T, f *fakeSite, c Config) Summary {
	t.Helper()
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 || f.finishes != 1 || len(s.Failures) != 0 {
		t.Fatalf("night not published: %+v err=%v starts=%d finishes=%d", s, err, f.starts, f.finishes)
	}
	return s
}

func wantNote(t *testing.T, s Summary, want ScoreConfig) {
	t.Helper()
	if s.ScoreConfig == nil || !reflect.DeepEqual(*s.ScoreConfig, want) {
		t.Fatalf("score config note %+v, want %+v", s.ScoreConfig, want)
	}
}

// A2 done-when: a night the worker scores with a test rules document (a
// ticked flask card, enchants off) and the hosted snapshot equals, byte for
// byte, the app pipeline's night given the same overlay.
func TestScoreConfigOverlayParity(t *testing.T) {
	sc := fixtureConfig(t)
	f, c := scoreConfigSite(t, sc)
	s := runMerged(t, f, c)
	raw := f.uploadedRaw(t)
	got := f.workerNight(t)
	want := appNight(t, raw, appConfig(t, sc.rules.body, sc.baseline.body))
	if !bytes.Equal(got, want) {
		t.Fatalf("worker night differs from the app's night under the same overlay:\nworker %.600s\napp    %.600s", got, want)
	}
	// Guard the fixture: both documents must show in the night, and the
	// rules must change scores, not only the config label.
	builtIn := appNight(t, raw, appConfig(t, nil, sc.baseline.body))
	if !bytes.Contains(got, []byte(`+rules.7"`)) || !bytes.Contains(got, []byte(`"external:forever-logs:2026-01-02"`)) || reflect.DeepEqual(withoutLabels(t, got), withoutLabels(t, builtIn)) {
		t.Fatal("fixture: the night does not show the hosted rules and baseline")
	}
	if f.configCalls != 1 || f.configBodies != 2 {
		t.Fatalf("score_config calls=%d downloads=%d, want 1 and 2", f.configCalls, f.configBodies)
	}
	wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1"})
}

// A2 done-when: a document the app's loader refuses gives the built-in rules
// (the app's loader without the overlay), and the night still publishes. The
// app itself would keep its last accepted cached rules (WORKER.md).
func TestScoreConfigRefusedRulesScoreBuiltIn(t *testing.T) {
	good := fixtureBytes(t, "rules-body.json")
	for name, doc := range map[string]*siteDoc{
		"reader_refuses":    {int64(7), bytes.Replace(good, []byte(`"schema": 1,`), []byte(`"schema": 2,`), 1)},
		"revision_mismatch": {int64(8), good},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "reader_refuses" {
				// The app's own check refuses this document.
				if _, err := cfg.LoadHostedFS(os.DirFS("../../../rules/raid"), doc.body); !errors.Is(err, cfg.ErrHostedRulesRefused) {
					t.Fatalf("fixture: the app accepts the document: %v", err)
				}
			}
			sc := fixtureConfig(t)
			sc.rules = doc
			f, c := scoreConfigSite(t, sc)
			s := runMerged(t, f, c)
			want := appNight(t, f.uploadedRaw(t), appConfig(t, nil, sc.baseline.body))
			if got := f.workerNight(t); !bytes.Equal(got, want) {
				t.Fatalf("refused rules: worker night is not the built-in night:\n%.400s", got)
			}
			wantNote(t, s, ScoreConfig{Rules: "built_in", Baseline: "hosted:2026-01-02.1", Notes: []string{fmt.Sprintf("rules_refused:%d", doc.id)}})
		})
	}
}

// A refused snapshot gives role baselines, with the hosted rules kept.
func TestScoreConfigRefusedBaselineScoresRole(t *testing.T) {
	good := fixtureBytes(t, "baseline-body.json")
	for name, doc := range map[string]*siteDoc{
		"loader_refuses":   {"2026-01-02.1", bytes.Replace(good, []byte(`"schema"`), []byte(`"schemaX"`), 1)},
		"version_mismatch": {"2026-01-03.1", good},
	} {
		t.Run(name, func(t *testing.T) {
			if !bytes.Contains(good, []byte(`"schema"`)) {
				t.Fatal("fixture: no schema key")
			}
			sc := fixtureConfig(t)
			sc.baseline = doc
			f, c := scoreConfigSite(t, sc)
			s := runMerged(t, f, c)
			got := f.workerNight(t)
			want := appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, nil))
			if !bytes.Equal(got, want) || bytes.Contains(got, []byte("external:forever-logs")) {
				t.Fatalf("refused baseline: worker night is not the role-baseline night:\n%.400s", got)
			}
			wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "role", Notes: []string{"baseline_refused:" + doc.id.(string)}})
		})
	}
}

// A2 test: a second run on the same revision and version downloads nothing:
// the cache in the state dir is named in have, the site answers unchanged,
// and the night is still scored with the documents (from the cache).
func TestScoreConfigCacheHitDownloadsOnce(t *testing.T) {
	sc := fixtureConfig(t)
	f, c := scoreConfigSite(t, sc)
	runMerged(t, f, c)
	if f.configBodies != 2 || !jsonEqual(t, f.configRequests[0], fixtureBytes(t, "request-empty.json")) {
		t.Fatalf("first run downloads=%d request=%s, want 2 and the frozen request-empty.json", f.configBodies, f.configRequests[0])
	}
	for _, name := range []string{rulesCacheName, baselineCacheName} {
		info, err := os.Lstat(filepath.Join(c.StateDir, scoreConfigDir, name))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			t.Fatalf("cache %s: %v %v", name, info, err)
		}
	}
	// The next run: the same night offered again by a fresh site holding the
	// same documents, with the same state dir.
	again, _ := scoreConfigSite(t, sc)
	c2 := pipelineMergeConfig(t, again)
	c2.StateDir = c.StateDir
	s := runMerged(t, again, c2)
	if again.configCalls != 1 || again.configBodies != 0 {
		t.Fatalf("second run: score_config calls=%d downloads=%d, want 1 and 0", again.configCalls, again.configBodies)
	}
	if !jsonEqual(t, again.configRequests[0], fixtureBytes(t, "request.json")) {
		t.Fatalf("second run's request %s, want the frozen request.json", again.configRequests[0])
	}
	if want := appNight(t, again.uploadedRaw(t), appConfig(t, sc.rules.body, sc.baseline.body)); !bytes.Equal(again.workerNight(t), want) {
		t.Fatal("cached documents did not score the night")
	}
	wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1"})
	// A new revision is downloaded once, and replaces the cache.
	next := bytes.Replace(sc.rules.body, []byte(`"revision": 7,`), []byte(`"revision": 8,`), 1)
	third, _ := scoreConfigSite(t, &fakeScoreConfig{rules: &siteDoc{int64(8), next}, baseline: sc.baseline})
	c3 := pipelineMergeConfig(t, third)
	c3.StateDir = c.StateDir
	s = runMerged(t, third, c3)
	if third.configCalls != 1 || third.configBodies != 1 || s.ScoreConfig.Rules != "hosted:8" {
		t.Fatalf("new revision: calls=%d downloads=%d note=%+v", third.configCalls, third.configBodies, s.ScoreConfig)
	}
}

// One score_config call per run, however many nights use it; each use gets
// its own detached snapshot.
func TestScoreConfigOneCallPerRun(t *testing.T) {
	f, c := scoreConfigSite(t, fixtureConfig(t))
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	cl := newClient(c, testToken)
	var s Summary
	first, err := cl.scoreRules(context.Background(), c, st, &s)
	if err != nil {
		t.Fatal(err)
	}
	first.Enchants.EnchantableSlots = append(first.Enchants.EnchantableSlots, "chest")
	second, err := cl.scoreRules(context.Background(), c, st, &s)
	if err != nil || f.configCalls != 1 || len(second.Enchants.EnchantableSlots) != 0 || second.ConfigVersion() != first.ConfigVersion() {
		t.Fatalf("calls=%d err=%v slots=%v", f.configCalls, err, second.Enchants.EnchantableSlots)
	}
}

// A site without score_config (404, or 405) leaves the worker exactly as it
// was: cfg.Load(RAID_WORKER_RULES_DIR), built-in rules and whatever baseline
// that directory holds (none in the shipped rules: role baselines).
func TestScoreConfigUnavailableKeepsTodaysBehaviour(t *testing.T) {
	for _, status := range []int{404, 405} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			sc := &fakeScoreConfig{status: status, reply: []byte("<!DOCTYPE html>")}
			f, c := scoreConfigSite(t, sc)
			s := runMerged(t, f, c)
			if f.configCalls != 1 {
				t.Fatalf("score_config calls=%d", f.configCalls)
			}
			if got, want := f.workerNight(t), appNight(t, f.uploadedRaw(t), rules(t)); !bytes.Equal(got, want) {
				t.Fatal("night differs from today's (cfg.Load of the rules dir)")
			}
			wantNote(t, s, ScoreConfig{Rules: "built_in", Baseline: "rules_dir", Notes: []string{"score_config_unavailable"}})
		})
	}
}

// Nothing saved on the site (both null): built-in rules, the rules dir's
// baseline, and a cache left by an earlier run is removed.
func TestScoreConfigNoneSaved(t *testing.T) {
	f, c := scoreConfigSite(t, &fakeScoreConfig{})
	dir := filepath.Join(c.StateDir, scoreConfigDir)
	cached := &configDoc{Revision: 7, SHA256: sum(fixtureBytes(t, "rules-body.json")), Body: fixtureBytes(t, "rules-body.json")}
	if err := os.MkdirAll(c.StateDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := storeConfigCache(dir, rulesCacheName, cached, true); err != nil {
		t.Fatal(err)
	}
	s := runMerged(t, f, c)
	if got, want := f.workerNight(t), appNight(t, f.uploadedRaw(t), rules(t)); !bytes.Equal(got, want) {
		t.Fatal("night differs from the built-in night")
	}
	if _, err := os.Lstat(filepath.Join(dir, rulesCacheName)); !os.IsNotExist(err) {
		t.Fatalf("withdrawn rules still cached: %v", err)
	}
	wantNote(t, s, ScoreConfig{Rules: "built_in", Baseline: "rules_dir", Notes: []string{"no_site_baseline", "no_site_rules"}})
}

// A site error is not a refusal: the night is not scored with a guess, it is
// deferred like any other site failure and retried on a later run.
func TestScoreConfigSiteErrorDefersNight(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		reply  string
		want   error
	}{
		"503":           {503, string(fixtureBytes(t, "response-503.json")), ErrRetry},
		"401":           {401, string(fixtureBytes(t, "response-401.json")), ErrAuth},
		"bad_sha":       {200, strings.Replace(string(fixtureBytes(t, "response-both.json")), sum(fixtureBytes(t, "rules-body.json")), strings.Repeat("0", 64), 1), ErrProtocol},
		"unchanged_new": {200, string(fixtureBytes(t, "response-unchanged.json")), ErrProtocol},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := scoreConfigSite(t, &fakeScoreConfig{status: tc.status, reply: []byte(tc.reply)})
			s, err := Run(context.Background(), c, io.Discard)
			if s.Merged != 0 || f.starts != 0 || err == nil {
				t.Fatalf("published despite a score_config error: %+v err=%v", s, err)
			}
			if tc.want == ErrAuth {
				if err != ErrAuth {
					t.Fatalf("err=%v, want %v", err, ErrAuth)
				}
				return
			}
			if len(s.Failures) != 1 || s.Failures[0].Reason != tc.want.Error() {
				t.Fatalf("failures=%+v, want %v", s.Failures, tc.want)
			}
		})
	}
}

// The frozen reply fixtures decode as the contract says.
func TestScoreConfigFrozenFixtures(t *testing.T) {
	rulesBody, baselineBody := fixtureBytes(t, "rules-body.json"), fixtureBytes(t, "baseline-body.json")
	decode := func(name string, cachedRules, cachedBaseline *configDoc) (*configDoc, *configDoc, error) {
		return decodeScoreConfig(fixtureBytes(t, name), cachedRules, cachedBaseline)
	}
	r, b, err := decode("response-both.json", nil, nil)
	if err != nil || r.Revision != 7 || !bytes.Equal(r.Body, rulesBody) || b.Version != "2026-01-02.1" || !bytes.Equal(b.Body, baselineBody) {
		t.Fatalf("response-both: %+v %+v %v", r, b, err)
	}
	if r, b, err := decode("response-none.json", nil, nil); r != nil || b != nil || err != nil {
		t.Fatalf("response-none: %v %v %v", r, b, err)
	}
	if got, gotB, err := decode("response-unchanged.json", r, b); got != r || gotB != b || err != nil {
		t.Fatalf("response-unchanged: %v", err)
	}
	if _, _, err := decode("response-unchanged.json", nil, nil); err != ErrProtocol {
		t.Fatalf("unchanged without a cache: %v", err)
	}
	for name, status := range map[string]int{"response-400.json": 400, "response-401.json": 401, "response-401-revoked.json": 401, "response-403.json": 403, "response-503.json": 503} {
		f, c := scoreConfigSite(t, &fakeScoreConfig{status: status, reply: fixtureBytes(t, name)})
		_, _, err := newClient(c, testToken).fetchScoreConfig(context.Background(), nil, nil)
		want := map[int]error{400: ErrProtocol, 401: ErrAuth, 403: ErrAuth, 503: ErrRetry}[status]
		if err != want || f.configCalls != 1 {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	// A reply outside the contract shape is a protocol error.
	rulesSHA := sum(rulesBody)
	for _, bad := range []string{
		`{"rules":null,"baseline":null,"x":1}`,
		`{"rules":null}`,
		`{"rules":null,"baseline":null}{}`,
		`{"rules":null,"rules":null,"baseline":null}`,
		`{"rules":{"revision":7,"sha256":"` + rulesSHA + `","body":"{}","x":1},"baseline":null}`,
		`{"rules":{"revision":7,"sha256":"` + rulesSHA + `"},"baseline":null}`,
		`{"rules":{"revision":7.0,"sha256":"` + rulesSHA + `","body":"{}"},"baseline":null}`,
		`{"rules":{"revision":"7","sha256":"` + rulesSHA + `","body":"{}"},"baseline":null}`,
		`{"rules":null,"baseline":{"version":"2026-01-02","sha256":"` + sum(baselineBody) + `","body":"{}"}}`,
		`{"rules":null,"baseline":{"version":"2026-01-02.1","sha256":"` + strings.ToUpper(sum(baselineBody)) + `","body":"{}"}}`,
	} {
		if _, _, err := decodeScoreConfig([]byte(bad), nil, nil); err != ErrProtocol {
			t.Errorf("accepted %s: %v", bad, err)
		}
	}
}

// withAvoidable is the frozen rules document with an officer avoidable section
// laid in (same revision).
func withAvoidable(t *testing.T, section string) []byte {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(fixtureBytes(t, "rules-body.json"), &d); err != nil {
		t.Fatal(err)
	}
	d["avoidable"] = json.RawMessage(section)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The worker build is part of the reader floor: it tells the site it reads the
// avoidable section, and one entry its bundle cannot apply drops that entry,
// never the officers' rules (no fall back to the built-in rules). The night
// equals the app's night under the same document.
func TestScoreConfigAvoidableEntryDroppedKeepsHostedRules(t *testing.T) {
	doc := withAvoidable(t, `{"enabled":true,"abilities":[{"encounterId":3337,"spellId":1250396,"enabled":false},{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	sc := fixtureConfig(t)
	sc.rules = &siteDoc{int64(7), doc}
	f, c := scoreConfigSite(t, sc)
	s := runMerged(t, f, c)
	if len(f.configReaders) != 1 || f.configReaders[0] != "avoidable-1" {
		t.Fatalf("score_config reader header %q", f.configReaders)
	}
	want := appNight(t, f.uploadedRaw(t), appConfig(t, doc, sc.baseline.body))
	if got := f.workerNight(t); !bytes.Equal(got, want) {
		t.Fatalf("worker night is not the app's night under the same document:\n%.400s", got)
	}
	wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1", Notes: []string{"avoidable_dropped:1"}})
}
