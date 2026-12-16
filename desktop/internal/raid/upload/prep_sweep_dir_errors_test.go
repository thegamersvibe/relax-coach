//go:build !windows

package upload

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #215 Low-3: the read-error branches of the prep sweep, on Linux/macOS
// permissions (root reads and lists through them, so the tests skip there).

// chmodFor sets path's mode for the rest of the test; the cleanup restores
// 0700 first, so t.TempDir can remove the tree.
func chmodFor(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0700) })
}

// writeOrphanCopy adds a frozen copy that no job and no receipt references:
// a save sweep that reads everything deletes it.
func writeOrphanCopy(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, prepDir), 0700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(dir, prepDir, strings.Repeat("d", 64)+".gz")
	if err := os.WriteFile(orphan, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	return orphan
}

// A receipt whose Lstat fails with anything but "not there" (here: the folder
// cannot be searched) is unreadable, not "no receipt": the sweep keeps every
// copy on it (cleanPrepLocked returns on the error), as for a read error. The
// sweep itself cannot reach this on Linux (its prep folder Lstat needs the
// same search permission and returns first), so the rule is pinned at
// readReceiptPrep, the one call the sweep makes per receipt.
func TestReadReceiptLstatErrorIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	writeReceiptWithPrep(t, dir)
	hash := strings.Repeat("b", 64)
	chmodFor(t, dir, 0600) // read, no search
	_, err := os.Lstat(filepath.Join(dir, "raw-"+hash+".json"))
	if err == nil {
		t.Skip("running with permissions that search a mode-0600 folder (root)")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Fatalf("control: Lstat says the receipt is not there: %v", err)
	}
	d, complete, err := readReceiptPrep(dir, hash)
	if !errors.Is(err, errReceiptUnreadable) || d != nil || complete {
		t.Fatalf("Lstat error: prep %v complete %v err %v; want errReceiptUnreadable", d, complete, err)
	}
	// Control: searchable again, the same receipt reads as complete with its prep.
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if d, complete, err := readReceiptPrep(dir, hash); err != nil || !complete || d == nil {
		t.Fatalf("control: prep %v complete %v err %v", d, complete, err)
	}
}

// The state folder cannot be listed, so not every receipt was read: the
// sweep deletes nothing, not even a copy nothing references. Once the folder
// lists again the same sweep takes that copy and keeps the receipt-held one.
func TestPrepSweepKeepsCopiesWhenTheStateFolderCannotBeListed(t *testing.T) {
	m, dir := newSweepManager(t)
	_, gz := writeReceiptWithPrep(t, dir)
	orphan := writeOrphanCopy(t, dir)
	chmodFor(t, dir, 0300) // search and write, no listing
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("running with permissions that list a mode-0300 folder (root)")
	}
	if st, err := os.Lstat(filepath.Join(dir, prepDir)); err != nil || !st.IsDir() {
		t.Fatalf("control: the prep folder must still be reachable: %v", err)
	}
	sweep(m)
	for _, p := range []string{gz, orphan} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("copy deleted while the state folder could not be listed: %v", err)
		}
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	sweep(m)
	if _, err := os.Stat(gz); err != nil {
		t.Fatalf("control: receipt-held copy deleted: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("control: unreferenced copy kept once the folder listed: %v", err)
	}
}

// The prep folder cannot be listed: the sweep returns and deletes nothing.
// Once it lists again the orphan goes.
func TestPrepSweepKeepsCopiesWhenThePrepFolderCannotBeListed(t *testing.T) {
	m, dir := newSweepManager(t)
	_, gz := writeReceiptWithPrep(t, dir)
	orphan := writeOrphanCopy(t, dir)
	p := filepath.Join(dir, prepDir)
	chmodFor(t, p, 0300)
	if _, err := os.ReadDir(p); err == nil {
		t.Skip("running with permissions that list a mode-0300 folder (root)")
	}
	sweep(m)
	for _, f := range []string{gz, orphan} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("copy deleted while the prep folder could not be listed: %v", err)
		}
	}
	if err := os.Chmod(p, 0700); err != nil {
		t.Fatal(err)
	}
	sweep(m)
	if _, err := os.Stat(gz); err != nil {
		t.Fatalf("control: receipt-held copy deleted: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("control: unreferenced copy kept once the prep folder listed: %v", err)
	}
}
