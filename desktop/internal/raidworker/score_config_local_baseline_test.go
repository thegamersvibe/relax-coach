package raidworker

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// rulesDirWithBaseline is a copy of rules/raid holding baseline as its
// baseline-forever.json.
func rulesDirWithBaseline(t *testing.T, baseline []byte) string {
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
	if err = os.WriteFile(filepath.Join(dir, foreverFileName), baseline, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// PR #144 review, point 3: the rules dir's baseline-forever.json is read only
// when the site sends no baseline (the site has no score_config, or saved
// none). A hosted baseline replaces it, so a damaged local copy must not stop
// the run with configuration_invalid; the night publishes with the hosted
// documents. With no hosted baseline the local file is the baseline again,
// and a damaged one is still configuration_invalid.
func TestScoreConfigLocalBaselineOnlyWhenSiteSendsNone(t *testing.T) {
	damaged := []byte(`{"schema": 1, "version":`)
	t.Run("hosted_baseline", func(t *testing.T) {
		sc := fixtureConfig(t)
		f, c := scoreConfigSite(t, sc)
		c.RulesDir = rulesDirWithBaseline(t, damaged)
		s := runMerged(t, f, c)
		if want := appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, sc.baseline.body)); !bytes.Equal(f.workerNight(t), want) {
			t.Fatal("the night is not scored with the hosted documents")
		}
		wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1"})
	})
	t.Run("refused_hosted_baseline", func(t *testing.T) {
		sc := fixtureConfig(t)
		sc.baseline = &siteDoc{"2026-01-03.1", sc.baseline.body} // version mismatch: refused
		f, c := scoreConfigSite(t, sc)
		c.RulesDir = rulesDirWithBaseline(t, damaged)
		s := runMerged(t, f, c)
		wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "role", Notes: []string{"baseline_refused:2026-01-03.1"}})
	})
	for name, sc := range map[string]*fakeScoreConfig{
		"no_site_baseline": {rules: fixtureConfig(t).rules},
		"no_score_config":  {status: 404, reply: []byte("<!DOCTYPE html>")},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := scoreConfigSite(t, sc)
			c.RulesDir = rulesDirWithBaseline(t, damaged)
			s, err := Run(context.Background(), c, io.Discard)
			if err != ErrConfig || s.Merged != 0 || f.starts != 0 {
				t.Fatalf("a damaged rules-dir baseline in use: %+v err=%v starts=%d, want %v", s, err, f.starts, ErrConfig)
			}
		})
	}
}
