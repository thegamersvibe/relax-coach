package raidrules

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

// forgetProcessMarks starts "a new process": the in-memory withdrawals are
// gone and only what is on disk remains.
func forgetProcessMarks(t *testing.T) {
	t.Helper()
	withdrawnDirs.Range(func(k, _ any) bool {
		withdrawnDirs.Delete(k)
		return true
	})
}

// A withdrawal whose mark cannot be written in full (the disk fills up while
// the mark's text is written) still holds on a later start: the mark exists
// from its first byte on, and any file at its name means withdrawn (review of
// #130, round 4, finding 1).
func TestHostedRulesPartlyWrittenMarkStillWithdraws(t *testing.T) {
	skipWithoutReadOnlyFolders(t)
	appData, dir, _ := cachedRules(t)
	readOnly(t, dir)
	write := writeSnapshot
	t.Cleanup(func() { writeSnapshot = write })
	writeSnapshot = func(*os.File, []byte) error { return syscall.ENOSPC }
	if err := ClearHostedRules(dir); err == nil {
		t.Fatal("the cache was removed: the locked delete was not exercised")
	}
	writeSnapshot = write
	forgetProcessMarks(t)
	if src := scoredSource(t, dir); src.Hosted {
		t.Fatalf("fresh start after a withdrawal whose mark could not be written in full scores revision %d, want the built-in rules", src.Revision)
	}
	if tag := HostedRulesETag(dir); tag != "" {
		t.Fatalf("fresh start sends the tag %s for a withdrawn cache", tag)
	}
	if _, err := os.Lstat(filepath.Join(appData, "raid-rules.withdrawn")); err != nil {
		t.Fatalf("no mark on disk: %v", err)
	}
}

// linkedAppData is a cache folder inside an app data folder reached through a
// link: the link stands for a junction or link someone put there.
func linkedAppData(t *testing.T) (real, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	real = t.TempDir()
	link := filepath.Join(t.TempDir(), "ForeverCoach")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(link, "raid-rules")
	if _, err := StoreHostedRules(dir, rulesGolden(t)); err != nil {
		t.Fatal(err)
	}
	return real, dir
}

// The app data folder above the cache must be a plain folder too, for the
// probe, the mark write and the mark removal (review of #130, round 4,
// finding 2).
func TestHostedRulesLinkedAppDataFolderIsNotTrusted(t *testing.T) {
	t.Run("probe", func(t *testing.T) {
		_, dir := linkedAppData(t)
		if src := scoredSource(t, dir); src.Hosted {
			t.Fatalf("a cache under a linked app data folder scores revision %d, want the built-in rules", src.Revision)
		}
		if tag := HostedRulesETag(dir); tag != "" {
			t.Fatalf("a cache under a linked app data folder sends the tag %s", tag)
		}
	})
	t.Run("mark write", func(t *testing.T) {
		skipWithoutReadOnlyFolders(t)
		real, dir := linkedAppData(t)
		readOnly(t, filepath.Join(real, "raid-rules"))
		t.Cleanup(func() { forgetProcessMarks(t) })
		if err := ClearHostedRules(dir); err == nil {
			t.Fatal("the cache was removed: the locked delete was not exercised")
		}
		if _, err := os.Lstat(filepath.Join(real, "raid-rules.withdrawn")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a mark was written through the linked folder: %v", err)
		}
	})
	t.Run("mark removal", func(t *testing.T) {
		real, dir := linkedAppData(t)
		mark := filepath.Join(real, "raid-rules.withdrawn")
		if err := os.WriteFile(mark, []byte("no_rules\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := StoreHostedRules(dir, rulesGolden(t)); err == nil {
			t.Fatal("the store lifted a withdrawal through a linked folder")
		}
		if _, err := os.Lstat(mark); err != nil {
			t.Fatalf("the mark was removed through the linked folder: %v", err)
		}
	})
}

// A store that saves the document but cannot lift the withdrawal says so
// (ErrWithdrawalNotLifted), and the cache stays withdrawn.
func TestHostedRulesStoreNamesAWithdrawalItCannotLift(t *testing.T) {
	appData, dir, golden := cachedRules(t)
	mark := filepath.Join(appData, "raid-rules.withdrawn")
	if err := os.Mkdir(mark, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mark, "x"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreHostedRules(dir, golden); !errors.Is(err, ErrWithdrawalNotLifted) {
		t.Fatalf("store error %v, want ErrWithdrawalNotLifted", err)
	}
	if src := scoredSource(t, dir); src.Hosted {
		t.Fatal("the cache scores while the withdrawal stays saved")
	}
}
