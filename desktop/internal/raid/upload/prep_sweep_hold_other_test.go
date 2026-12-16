//go:build !windows

package upload

import (
	"os"
	"testing"
)

// holdUnreadable removes read permission so os.ReadFile fails until release
// restores it. Root reads through permissions, so the test is skipped there.
func holdUnreadable(t *testing.T, path string) func() {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(path); err == nil {
		f.Close()
		_ = os.Chmod(path, 0600)
		t.Skip("running with permissions that read a mode-0 file (root)")
	}
	return func() { _ = os.Chmod(path, 0600) }
}
