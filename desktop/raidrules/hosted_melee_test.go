package raidrules

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// W3 melee cells (D1 = b): baseline-melee.json is a hosted cache of its own
// beside baseline-forever.json, kept only when this app's loader accepts it.

func meleeFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "melee-snapshot-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStoreHostedMeleeCachesAValidDownload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	b := meleeFixture(t)
	v, err := StoreHostedMelee(dir, b)
	if err != nil || v != "2026-12-20.1" {
		t.Fatalf("store: %q, %v", v, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "baseline-melee.json"))
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("cache bytes: %v", err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(filepath.Join(dir, "baseline-melee.json")); st.Mode().Perm() != 0600 {
			t.Fatalf("cache mode %v", st.Mode())
		}
	}
	if HostedMeleeETag(dir) != quotedHash(b) {
		t.Fatal("no tag for an accepted cache")
	}
	if _, err := os.Stat(filepath.Join(dir, hostedName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a melee store touched the snapshot cache")
	}
}

func TestStoreHostedMeleeRefusesAndKeepsTheCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	b := meleeFixture(t)
	if _, err := StoreHostedMelee(dir, b); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{
		"schema 2":         bytes.Replace(b, []byte(`"schema": 1`), []byte(`"schema": 2`), 1),
		"not json":         []byte("nope"),
		"forever snapshot": sharedFixture(t),
		"unknown metric":   bytes.Replace(b, []byte(`"crit_crush"`), []byte(`"dps"`), 1),
	} {
		if _, err := StoreHostedMelee(dir, bad); !errors.Is(err, ErrHostedRefused) {
			t.Errorf("%s: err = %v, want ErrHostedRefused", name, err)
		}
	}
	got, _ := os.ReadFile(filepath.Join(dir, "baseline-melee.json"))
	if !bytes.Equal(got, b) {
		t.Fatal("a refused download changed the cache")
	}
}

// An app that is told melee bytes are its snapshot refuses them and keeps
// its cache: why the cells can never ride in baseline-forever.json.
func TestForeverSnapshotRefusesMeleeBytes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	if _, err := StoreHosted(dir, meleeFixture(t)); !errors.Is(err, ErrHostedRefused) {
		t.Fatalf("melee bytes as the snapshot: %v", err)
	}
}

func TestHostedMeleeLoadedWithTheRules(t *testing.T) {
	forever := filepath.Join(t.TempDir(), "baseline-forever.json")
	writeFile(t, forever, sharedFixture(t))
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	if _, err := StoreHostedMelee(dir, meleeFixture(t)); err != nil {
		t.Fatal(err)
	}
	load := func() (bool, error) {
		c, err := cachedWithMelee(embedded, func() (string, error) { return forever, nil }, nil, func() string { return filepath.Join(dir, "baseline-melee.json") })()
		return c.Melee != nil, err
	}
	if got, err := load(); err != nil || !got {
		t.Fatalf("accepted cache: melee=%v, %v", got, err)
	}
	// An unusable cache (damaged, or refused by this app after an update) is
	// ignored: scoring keeps running without melee cells.
	writeFile(t, filepath.Join(dir, "baseline-melee.json"), []byte(`{"schema":9}`))
	if got, err := load(); err != nil || got {
		t.Fatalf("unusable cache: melee=%v, %v", got, err)
	}
	if HostedMeleeETag(dir) != "" {
		t.Fatal("a tag for a cache this app refuses")
	}
	// A link is never followed.
	os.Remove(filepath.Join(dir, "baseline-melee.json"))
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	writeFile(t, target, meleeFixture(t))
	if err := os.Symlink(target, filepath.Join(dir, "baseline-melee.json")); err == nil {
		if got, err := load(); err != nil || got {
			t.Fatalf("linked cache: melee=%v, %v", got, err)
		}
	}
	// No cache at all: no melee, no error.
	os.Remove(filepath.Join(dir, "baseline-melee.json"))
	if got, err := load(); err != nil || got {
		t.Fatalf("no cache: melee=%v, %v", got, err)
	}
}
