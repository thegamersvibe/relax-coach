package raidrules

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The site's shared golden (pinned by sha256 in the cfg tests).
func rulesGolden(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", "raid", "cfg", "testdata", "hosted-rules", "raid-prep-rules-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHostedRulesDirIsBesideTheBaselineCache(t *testing.T) {
	dir, err := HostedRulesDir()
	if err != nil {
		t.Fatal(err)
	}
	base, _ := os.UserConfigDir()
	if dir != filepath.Join(base, "ForeverCoach", "raid-rules") {
		t.Fatalf("rules cache dir %q", dir)
	}
}

// The cache holds only a document this app's loader accepts with the
// built-in files; a refused download leaves it exactly as it was.
func TestHostedRulesStoreKeepsOnlyAcceptedDocuments(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-rules")
	golden := rulesGolden(t)
	revision, err := StoreHostedRules(dir, golden)
	if err != nil || revision != 3 {
		t.Fatalf("golden: revision %d, %v", revision, err)
	}
	path := filepath.Join(dir, hostedRulesName)
	if b, _ := os.ReadFile(path); !bytes.Equal(b, golden) {
		t.Fatal("cache does not hold the exact bytes")
	}
	if HostedRulesETag(dir) != quotedSHA(golden) {
		t.Fatalf("tag %q", HostedRulesETag(dir))
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(path); st.Mode().Perm() != 0600 {
			t.Fatalf("cache mode %v", st.Mode().Perm())
		}
		if st, _ := os.Stat(dir); st.Mode().Perm() != 0700 {
			t.Fatalf("cache dir mode %v", st.Mode().Perm())
		}
	}
	for name, raw := range map[string][]byte{
		"site refusal":        bytes.Replace(golden, []byte(`"schema": 1`), []byte(`"schema": 2`), 1),
		"app loader refusal":  bytes.Replace(golden, []byte(`"flask": { "required": true, "only": [900101] }`), []byte(`"flask": { "required": true, "only": [900103] }`), 1),
		"not JSON":            []byte("<html>"),
		"over the byte cap":   append(bytes.Repeat([]byte(" "), cfg.HostedRulesMaxBytes()), golden...),
		"revision 0 (a seed)": bytes.Replace(golden, []byte(`"revision": 3`), []byte(`"revision": 0`), 1),
	} {
		if bytes.Equal(raw, golden) {
			t.Fatalf("%s: edit did not apply", name)
		}
		if _, err := StoreHostedRules(dir, raw); !errors.Is(err, ErrHostedRulesRefused) {
			t.Errorf("%s: err = %v", name, err)
		}
		if b, _ := os.ReadFile(path); !bytes.Equal(b, golden) {
			t.Fatalf("%s: the cache changed", name)
		}
	}
}

// A cache this app no longer accepts gets no tag, so the site sends the bytes again.
func TestHostedRulesETagOnlyForAUsableCache(t *testing.T) {
	dir := t.TempDir()
	if HostedRulesETag(dir) != "" {
		t.Fatal("tag without a cache")
	}
	writeFile(t, filepath.Join(dir, hostedRulesName), []byte(`{"schema":1}`))
	if HostedRulesETag(dir) != "" {
		t.Fatal("tag for an unusable cache")
	}
}

// 404 no_rules: nothing is saved on the site, so the cache goes and the
// built-in files score.
func TestHostedRulesClear(t *testing.T) {
	dir := t.TempDir()
	if err := ClearHostedRules(dir); err != nil {
		t.Fatalf("clearing no cache: %v", err)
	}
	if _, err := StoreHostedRules(dir, rulesGolden(t)); err != nil {
		t.Fatal(err)
	}
	if err := ClearHostedRules(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, hostedRulesName)); !os.IsNotExist(err) {
		t.Fatalf("cache still there: %v", err)
	}
}

func rulesAt(path string) func() (string, error) { return func() (string, error) { return path, nil } }

func TestConfigLaysTheCachedRulesOverTheBuiltInFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := StoreHostedRules(dir, rulesGolden(t)); err != nil {
		t.Fatal(err)
	}
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	if err != nil {
		t.Fatal(err)
	}
	if c.RulesSource() != (cfg.RulesSource{Hosted: true, Revision: 3, Saved: "2026-12-08"}) || !strings.HasSuffix(c.ConfigVersion(), "+rules.3") {
		t.Fatalf("source %+v version %q", c.RulesSource(), c.ConfigVersion())
	}
	if card, ok := c.PrepCardFor("", "", "tank"); !ok || len(card.Flask.Only) != 1 || card.Flask.Only[0] != 900101 {
		t.Fatalf("tank card %+v", card)
	}
}

// Never blocks: a missing, unusable or non-regular cache means the built-in
// files, with no error.
func TestConfigFallsBackToTheBuiltInFiles(t *testing.T) {
	want, err := cached(embedded)()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	writeFile(t, good, rulesGolden(t))
	link := filepath.Join(dir, "link.json")
	cases := map[string]string{
		"missing":  filepath.Join(dir, "none.json"),
		"refused":  filepath.Join(dir, "refused.json"),
		"not JSON": filepath.Join(dir, "html.json"),
		"folder":   dir,
	}
	writeFile(t, cases["refused"], bytes.Replace(rulesGolden(t), []byte(`"missingPrepItem": 25`), []byte(`"missingPrepItem": 23`), 1))
	writeFile(t, cases["not JSON"], []byte("<html>"))
	if runtime.GOOS != "windows" {
		if err := os.Symlink(good, link); err != nil {
			t.Fatal(err)
		}
		cases["symlink"] = link
	}
	for name, path := range cases {
		c, err := cachedWithRules(embedded, nil, rulesAt(path))()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.RulesSource() != (cfg.RulesSource{}) || c.ConfigVersion() != want.ConfigVersion() || c.Scoring.CountPenalties["missing_prep_item"] != want.Scoring.CountPenalties["missing_prep_item"] {
			t.Errorf("%s: source %+v version %q", name, c.RulesSource(), c.ConfigVersion())
		}
	}
	// A path error falls back too.
	c, err := cachedWithRules(embedded, nil, func() (string, error) { return "", errors.New("no folder") })()
	if err != nil || c.RulesSource().Hosted {
		t.Fatalf("path error: %+v, %v", c.RulesSource(), err)
	}
}

// The app's reader cap and the download cap are the site's one number.
func TestHostedRulesByteCapsAgree(t *testing.T) {
	if cfg.HostedRulesMaxBytes() != upload.RaidRulesMaxBytes {
		t.Fatalf("reader cap %d, download cap %d", cfg.HostedRulesMaxBytes(), upload.RaidRulesMaxBytes)
	}
}
