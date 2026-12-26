//go:build windows

package upload

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// holdOpen opens path the way a scanner does: readers allowed, no delete share.
func holdOpen(t *testing.T, path string) windows.Handle {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func daclString(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

func TestPrivateWriteWaitsOutBriefHolder(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, ".upload-held"), filepath.Join(dir, "device-token")
	if err := os.WriteFile(from, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	before := daclString(t, from)
	h := holdOpen(t, from)
	if err := os.Rename(from, to); !transientRename(err) {
		windows.CloseHandle(h)
		t.Fatalf("plain rename under a holder: %v", err)
	}
	go func() { time.Sleep(30 * time.Millisecond); windows.CloseHandle(h) }()
	if err := renameReplacing(from, to); err != nil {
		t.Fatal("rename did not wait out a brief holder:", err)
	}
	after := daclString(t, to)
	if after != before {
		t.Fatalf("security changed across the retry:\nbefore %s\nafter  %s", before, after)
	}
	t.Logf("owner and DACL kept across the retry: %s", after)
}

// The same through privateWrite: a file it replaces is held for a moment.
func TestPrivateWriteReplacesABrieflyHeldFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "upload-state.json")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	h := holdOpen(t, target)
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(200 * time.Millisecond)
		windows.CloseHandle(h)
	}()
	err := privateWrite(dir, "upload-state.json", []byte("new"))
	<-released
	if err != nil {
		t.Fatal("the save did not wait out a brief holder:", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
		t.Fatalf("saved %q, %v", got, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".upload-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestPrivateWriteGivesUpOnLastingHolder(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, ".upload-held"), filepath.Join(dir, "device-token")
	if err := os.WriteFile(from, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	h := holdOpen(t, from)
	defer windows.CloseHandle(h)
	start := time.Now()
	err := renameReplacing(from, to)
	if err == nil || !transientRename(err) {
		t.Fatalf("lasting holder: %v", err)
	}
	if took := time.Since(start); took < renameRetryBudget || took > 2*renameRetryBudget+time.Second {
		t.Fatalf("retry not bounded by its budget: %s", took)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatal("target appeared", err)
	}
}

func TestPrivateWriteDoesNotRetryOtherErrors(t *testing.T) {
	dir := t.TempDir()
	start := time.Now()
	err := renameReplacing(filepath.Join(dir, "missing"), filepath.Join(dir, "device-token"))
	if err == nil || transientRename(err) || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("non-transient error retried or misread: %v after %s", err, time.Since(start))
	}
}

// The case from the field, end to end: another program keeps the link file open
// past the retry time, so the rename fails for good.
func TestFailedLinkSaveKeepsTheWindowsRenameError(t *testing.T) {
	c, link := approvedLinkClient(t)
	target := filepath.Join(c.dir, "device-token")
	if err := os.WriteFile(target, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	h := holdOpen(t, target)
	defer windows.CloseHandle(h)
	logs := captureLog(t)
	done, err := c.PollLink(context.Background(), link)
	var cause *os.LinkError
	if done || !errors.As(err, &cause) || cause.Op != "rename" || !transientRename(err) {
		t.Fatalf("cause lost: done=%v %#v", done, err)
	}
	checkFailedSave(t, c, err, logs.String(), "rename")
	t.Logf("logged: %s", logs.String())
}
