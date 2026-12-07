package raidrules

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A linked hosted cache is never read, not even for its date: a newer snapshot
// behind a link must not win over an older usable file beside the exe.
func TestNewerBaselineIgnoresALinkedHostedCache(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "elsewhere.json")
	writeFile(t, target, dated(t, "2026-12-08", "1"))
	hosted, beside := filepath.Join(root, "hosted.json"), filepath.Join(root, "beside.json")
	if err := os.Symlink(target, hosted); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	writeFile(t, beside, dated(t, "2026-11-24", "1"))
	if got := newerBaseline(hosted, beside); got != beside {
		t.Fatalf("chose %s: the date was read through a link", filepath.Base(got))
	}
	if _, ok := snapshotDate(hosted, true); ok {
		t.Fatal("a linked hosted cache gave a date")
	}
}

// The cache file is private to this user (0600) and so is a folder StoreHosted
// creates (0700). Windows has no such bits, so this is checked elsewhere only.
func TestStoreHostedCacheIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits do not apply on Windows")
	}
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	if _, err := StoreHosted(dir, sharedFixture(t)); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, hostedName))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("cache file mode %v (%v); want 0600", st.Mode().Perm(), err)
	}
	st, err = os.Stat(dir)
	if err != nil || st.Mode().Perm() != 0700 {
		t.Fatalf("cache folder mode %v (%v); want 0700", st.Mode().Perm(), err)
	}
}

func TestStoreHostedKeepsAnOlderSnapshotFromTheSite(t *testing.T) {
	dir := t.TempDir()
	if _, err := StoreHosted(dir, dated(t, "2026-12-08", "1")); err != nil {
		t.Fatal(err)
	}
	older := dated(t, "2026-11-24", "1")
	// Intended: the site is the authority, so an older snapshot it serves replaces a newer cache.
	if version, err := StoreHosted(dir, older); err != nil || version != "2026-11-24.1" {
		t.Fatalf("older snapshot not stored: %q %v", version, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, hostedName)); err != nil || !bytes.Equal(got, older) {
		t.Fatalf("cache is not the older snapshot: %v", err)
	}
	if HostedETag(dir) != quotedSHA(older) {
		t.Fatal("tag does not follow the older snapshot")
	}
}
