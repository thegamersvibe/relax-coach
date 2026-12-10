package raidworker

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// PR #144 review, small point: <state>/score-config is a cache the worker
// owns. A symlink there is refused, never followed: nothing is read, written
// or removed through it, and the run scores with the documents it fetched,
// the summary noting that the cache was not kept.
func TestScoreConfigSymlinkedCacheDirRefused(t *testing.T) {
	sc := fixtureConfig(t)
	cachedRules := &configDoc{Revision: 7, SHA256: sum(sc.rules.body), Body: sc.rules.body}
	cachedBaseline := &configDoc{Version: "2026-01-02.1", SHA256: sum(sc.baseline.body), Body: sc.baseline.body}
	for name, site := range map[string]*fakeScoreConfig{
		"documents": sc,
		"none":      {},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := scoreConfigSite(t, site)
			// The link's target holds a valid cache for exactly the site's
			// documents, so following the link would show as an unchanged
			// reply (no download) or as a removed file.
			target := t.TempDir()
			if storeConfigCache(target, rulesCacheName, cachedRules, true) != nil || storeConfigCache(target, baselineCacheName, cachedBaseline, false) != nil {
				t.Fatal("fixture: cache")
			}
			before := dirFiles(t, target)
			if err := os.MkdirAll(c.StateDir, 0700); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(c.StateDir, scoreConfigDir)
			if err := os.Symlink(target, link); err != nil {
				t.Skip("no symlinks here:", err)
			}
			s := runMerged(t, f, c)
			if !jsonEqual(t, f.configRequests[0], fixtureBytes(t, "request-empty.json")) {
				t.Errorf("the request named a cache read through the link: %s", f.configRequests[0])
			}
			if !reflect.DeepEqual(dirFiles(t, target), before) {
				t.Error("the cache was written or removed through the link")
			}
			if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the link was replaced: %v %v", info, err)
			}
			want := ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1", Notes: []string{"cache_write_failed:rules", "cache_write_failed:baseline"}}
			if name == "none" {
				want = ScoreConfig{Rules: "built_in", Baseline: "rules_dir", Notes: []string{"no_site_baseline", "no_site_rules", "cache_write_failed:rules", "cache_write_failed:baseline"}}
			} else if f.configBodies != 2 || !bytes.Equal(f.workerNight(t), appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, sc.baseline.body))) {
				t.Errorf("the night is not scored with the fetched documents: downloads=%d", f.configBodies)
			}
			wantNote(t, s, want)
		})
	}
}

// dirFiles is every file in dir with its bytes.
func dirFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}
