package upload

import (
	"os"
	"syscall"
	"testing"
)

// holdUnreadable opens path with no sharing, as a scanner or backup tool
// can, so other opens fail until release is called.
func holdUnreadable(t *testing.T, path string) func() {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	// An elevated token with the backup privilege reads through the
	// exclusive hold (Go opens files with FILE_FLAG_BACKUP_SEMANTICS), so
	// the sweep would never see an unreadable receipt.
	if _, err := os.ReadFile(path); err == nil {
		_ = syscall.CloseHandle(h)
		t.Skip("receipt still readable while held (elevated token with backup privilege); lock not effective")
	}
	return func() { _ = syscall.CloseHandle(h) }
}
