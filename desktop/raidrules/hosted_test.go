package raidrules

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shared golden: the same synthetic bytes are pinned by the site's strict reader.
const sharedFixtureSHA = "9b59dd046ac6f774ffc13ea2be2ddded9821b682a8738bcc7f955798280410e7"

func sharedFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "forever-snapshot-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// dated moves every date in the fixture (version, date, fetchedUtc) and sets the revision.
func dated(t *testing.T, date, revision string) []byte {
	t.Helper()
	b := bytes.ReplaceAll(sharedFixture(t), []byte(`"2026-12-01.1"`), []byte(`"`+date+`.`+revision+`"`))
	return bytes.ReplaceAll(b, []byte(`"2026-12-01"`), []byte(`"`+date+`"`))
}

func quotedSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSharedGoldenFixturePinnedAndAccepted(t *testing.T) {
	b := sharedFixture(t)
	if got := quotedSHA(b); got != `"`+sharedFixtureSHA+`"` {
		t.Fatalf("shared fixture bytes changed: %s", got)
	}
	path := filepath.Join(t.TempDir(), "baseline-forever.json")
	writeFile(t, path, b)
	c, err := cachedWithBaseline(embedded, func() (string, error) { return path, nil })()
	if err != nil {
		t.Fatal(err)
	}
	if c.Forever == nil || c.Forever.Version != "2026-12-01.1" || c.Forever.Date != "2026-12-01" || len(c.Forever.Cells) != 5 {
		t.Fatalf("loader result %+v", c.Forever)
	}
	if _, date, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps"); !ok || date != "2026-12-01" {
		t.Fatal("fixture cell not usable")
	}
	if v, err := checkSnapshot(b); err != nil || v.Version != "2026-12-01.1" {
		t.Fatalf("hosted validation refused the shared fixture: %v", err)
	}
}

func TestHostedDirIsTheAppDataFolder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("APPDATA", root)
	t.Setenv("HOME", root)
	got, err := HostedDir()
	config, cerr := os.UserConfigDir()
	if err != nil || cerr != nil || got != filepath.Join(config, "ForeverCoach", "raid-baseline") {
		t.Fatalf("hosted dir %q: %v", got, err)
	}
}

func TestStoreHostedCachesAValidDownload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	b := sharedFixture(t)
	if HostedETag(dir) != "" {
		t.Fatal("tag without a cache")
	}
	version, err := StoreHosted(dir, b)
	if err != nil || version != "2026-12-01.1" {
		t.Fatalf("store: %q, %v", version, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "baseline-forever.json"))
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("cache bytes differ: %v", err)
	}
	if HostedETag(dir) != quotedSHA(b) {
		t.Fatalf("cached tag %q", HostedETag(dir))
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("stray files beside the cache: %d", len(entries))
	}
}

func TestStoreHostedRefusesInvalidAndKeepsTheCache(t *testing.T) {
	dir := t.TempDir()
	good := sharedFixture(t)
	if _, err := StoreHosted(dir, good); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dir, "baseline-forever.json")
	before, _ := os.Stat(cache)
	for name, raw := range map[string][]byte{
		"not json":            []byte("invalid"),
		"empty":               {},
		"threshold in file":   bytes.Replace(good, []byte(`"schema": 1,`), []byte(`"schema": 1, "min_entries": 3,`), 1),
		"unknown field":       bytes.Replace(good, []byte(`"schema": 1,`), []byte(`"schema": 1, "extra": 3,`), 1),
		"unknown profile":     bytes.Replace(good, []byte(`"WARRIOR.fury"`), []byte(`"WARRIOR.nonsense"`), 1),
		"schema 2":            bytes.Replace(good, []byte(`"schema": 1,`), []byte(`"schema": 2,`), 1),
		"two values":          append(append([]byte(nil), good...), good...),
		"p75 below median":    bytes.Replace(good, []byte(`"p75": 1004.25`), []byte(`"p75": 1.25`), 1),
		"date differs":        bytes.Replace(good, []byte(`"date": "2026-12-01"`), []byte(`"date": "2026-12-02"`), 1),
		"foreign attribution": bytes.Replace(good, []byte(`"Forever Logs"`), []byte(`"Other Logs"`), 1),
	} {
		version, err := StoreHosted(dir, raw)
		if err == nil || !errors.Is(err, ErrHostedRefused) {
			t.Errorf("%s: stored (%q, %v)", name, version, err)
		}
		got, rerr := os.ReadFile(cache)
		if rerr != nil || !bytes.Equal(got, good) {
			t.Fatalf("%s: the good cache was replaced", name)
		}
	}
	after, _ := os.Stat(cache)
	if !os.SameFile(before, after) {
		t.Fatal("a refused download touched the cache file")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("refusals left %d files", len(entries))
	}
}

func TestStoreHostedReplacesOnlyByRename(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "baseline-forever.json")
	old := sharedFixture(t)
	if _, err := StoreHosted(dir, old); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(cache)
	// A write that fails half way (disk full, crash) leaves the old cache whole.
	next := dated(t, "2026-12-08", "1")
	write := writeSnapshot
	t.Cleanup(func() { writeSnapshot = write })
	writeSnapshot = func(f *os.File, raw []byte) error {
		_, _ = f.Write(raw[:len(raw)/2])
		return errors.New("synthetic disk full")
	}
	if _, err := StoreHosted(dir, next); err == nil {
		t.Fatal("failed write reported success")
	}
	if got, _ := os.ReadFile(cache); !bytes.Equal(got, old) {
		t.Fatal("a failed write corrupted the cache")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("failed write left %d files", len(entries))
	}
	writeSnapshot = write
	if _, err := StoreHosted(dir, next); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(cache)
	if got, _ := os.ReadFile(cache); !bytes.Equal(got, next) || os.SameFile(before, after) {
		t.Fatal("cache not replaced by a new file (rename)")
	}
	if HostedETag(dir) != quotedSHA(next) {
		t.Fatal("tag does not follow the replaced cache")
	}
}

func TestStoreHostedRefusesANonRegularCache(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "elsewhere.json")
	writeFile(t, outside, []byte("keep"))
	if err := os.Symlink(outside, filepath.Join(dir, "baseline-forever.json")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if _, err := StoreHosted(dir, sharedFixture(t)); err == nil {
		t.Fatal("wrote through a link")
	}
	if got, _ := os.ReadFile(outside); string(got) != "keep" {
		t.Fatal("link target changed")
	}
	if HostedETag(dir) != "" {
		t.Fatal("a linked cache produced a tag")
	}
}

func TestHostedETagOnlyForACacheThisAppAccepts(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "baseline-forever.json"), []byte(`{"schema":1}`))
	if HostedETag(dir) != "" {
		t.Fatal("an unusable cache must not suppress a fresh download with 304")
	}
}

func TestNewerOfHostedAndBesideFile(t *testing.T) {
	root := t.TempDir()
	hosted, beside := filepath.Join(root, "hosted.json"), filepath.Join(root, "beside.json")
	older, newer := dated(t, "2026-11-24", "1"), dated(t, "2026-12-01", "1")
	sameDayHosted, sameDayBeside := dated(t, "2026-12-01", "1"), dated(t, "2026-12-01", "2")
	for _, tc := range []struct {
		name         string
		hosted, side []byte
		want         string
	}{
		{"nothing: the beside path, as today", nil, nil, beside},
		{"only the beside file", nil, newer, beside},
		{"only the hosted cache", newer, nil, hosted},
		{"hosted newer", newer, older, hosted},
		{"beside newer", older, newer, beside},
		{"same date: the shared hosted copy", sameDayHosted, sameDayBeside, hosted},
		{"hosted unusable", []byte("broken"), older, beside},
		{"beside unusable, hosted valid", older, []byte("broken"), hosted},
		{"both unusable: the beside path, so the loader reports it as today", []byte("broken"), []byte("broken"), beside},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for path, b := range map[string][]byte{hosted: tc.hosted, beside: tc.side} {
				_ = os.Remove(path)
				if b != nil {
					writeFile(t, path, b)
				}
			}
			if got := newerBaseline(hosted, beside); got != tc.want {
				t.Fatalf("chose %s; want %s", filepath.Base(got), filepath.Base(tc.want))
			}
		})
	}
}

func TestBaselinePathOrder(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("APPDATA", config)
	t.Setenv("HOME", config)
	dir, err := HostedDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = StoreHosted(dir, sharedFixture(t)); err != nil {
		t.Fatal(err)
	}
	// The test override wins over everything.
	t.Setenv("RELAX_RAID_BASELINE_PATH", "private-synthetic.json")
	if got, err := baselinePath(); err != nil || got != "private-synthetic.json" {
		t.Fatalf("override ignored: %q %v", got, err)
	}
	// No file beside the test binary: the valid hosted cache is used.
	t.Setenv("RELAX_RAID_BASELINE_PATH", "")
	got, err := baselinePath()
	if err != nil || got != filepath.Join(dir, "baseline-forever.json") {
		t.Fatalf("hosted cache not chosen: %q %v", got, err)
	}
	c, err := cachedWithBaseline(embedded, baselinePath)()
	if err != nil || c.Forever == nil || c.Forever.Version != "2026-12-01.1" {
		t.Fatalf("hosted cache not loaded: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(got), "ForeverCoach/raid-baseline/baseline-forever.json") {
		t.Fatal(got)
	}
}
