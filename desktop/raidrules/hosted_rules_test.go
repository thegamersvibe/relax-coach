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

// padded is b with spaces after it up to n bytes.
func padded(t *testing.T, b []byte, n int) []byte {
	t.Helper()
	if len(b) > n {
		t.Fatalf("fixture of %d bytes is over %d", len(b), n)
	}
	return append(bytes.Clone(b), bytes.Repeat([]byte(" "), n-len(b))...)
}

// allocatedBy is the heap bytes read allocates.
func allocatedBy(read func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	read()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A cache read stops one byte after its limit, before any check, so a huge
// damaged cache is never read whole while start waits. A cache at its limit
// is used; one byte over is not. The baseline cache keeps its own limit, the
// site's cap for a baseline download.
func TestHostedCacheReadsStopAfterTheLimit(t *testing.T) {
	rulesDir, baseDir := t.TempDir(), t.TempDir()
	rules, base := filepath.Join(rulesDir, hostedRulesName), filepath.Join(baseDir, hostedName)
	beside := filepath.Join(baseDir, "none.json")
	at := padded(t, rulesGolden(t), cfg.HostedRulesMaxBytes())
	writeFile(t, rules, at)
	if HostedRulesETag(rulesDir) != quotedSHA(at) {
		t.Fatal("a rules cache at the limit has no tag")
	}
	if c, err := cachedWithRules(embedded, nil, rulesAt(rules))(); err != nil || !c.RulesSource().Hosted {
		t.Fatalf("a rules cache at the limit is not used: %+v %v", c.RulesSource(), err)
	}
	at = padded(t, sharedFixture(t), upload.BaselineMaxBytes)
	writeFile(t, base, at)
	if HostedETag(baseDir) != quotedSHA(at) || newerBaseline(base, beside) != base {
		t.Fatal("a baseline cache at its limit is not used")
	}
	writeFile(t, base, append(at, ' '))
	if HostedETag(baseDir) != "" || newerBaseline(base, beside) != beside {
		t.Error("a baseline cache one byte over its limit is used")
	}
	// 256 MiB (sparse) caches: no read may take more than a fraction of that.
	for _, path := range []string{rules, base} {
		if err := os.Truncate(path, 256<<20); err != nil {
			t.Fatal(err)
		}
	}
	for name, read := range map[string]func(){
		"rules tag": func() {
			if HostedRulesETag(rulesDir) != "" {
				t.Error("a huge rules cache has a tag")
			}
		},
		"rules load": func() {
			if c, err := cachedWithRules(embedded, nil, rulesAt(rules))(); err != nil || c.RulesSource().Hosted {
				t.Errorf("a huge rules cache: %+v %v", c.RulesSource(), err)
			}
		},
		"baseline tag": func() {
			if HostedETag(baseDir) != "" {
				t.Error("a huge baseline cache has a tag")
			}
		},
		"baseline pick": func() {
			if newerBaseline(base, beside) != beside {
				t.Error("a huge baseline cache is picked")
			}
		},
	} {
		if n := allocatedBy(read); n > 64<<20 {
			t.Errorf("%s: %d MiB allocated for a 256 MiB cache", name, n>>20)
		}
	}
}

// Writes and deletes go only through a plain cache folder in the app data
// folder: a cache folder that is a link (or a junction) is refused, so
// nothing is written or deleted where it points.
func TestHostedCacheWritesRefuseALinkedFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating links needs privileges on Windows")
	}
	appData, outside := t.TempDir(), t.TempDir()
	for _, name := range []string{hostedRulesName, hostedName} {
		writeFile(t, filepath.Join(outside, name), []byte("keep"))
	}
	rules, base := filepath.Join(appData, "raid-rules"), filepath.Join(appData, "raid-baseline")
	for _, link := range []string{rules, base} {
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := StoreHostedRules(rules, rulesGolden(t)); err == nil {
		t.Error("rules written through a linked folder")
	}
	if _, err := StoreHosted(base, sharedFixture(t)); err == nil {
		t.Error("baseline written through a linked folder")
	}
	if err := ClearHostedRules(rules); err == nil {
		t.Error("rules cleared through a linked folder")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 2 {
		t.Fatalf("%d files where the links point, want the 2 kept", len(entries))
	}
	for _, name := range []string{hostedRulesName, hostedName} {
		if b, _ := os.ReadFile(filepath.Join(outside, name)); string(b) != "keep" {
			t.Errorf("%s changed where the link points", name)
		}
	}
}
