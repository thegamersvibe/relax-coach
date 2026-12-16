//go:build windows

package raidworker

import (
	"fmt"
	"os"
	"testing"
)

// The raid worker is a Linux one-shot service: on Windows lockState returns
// ErrConfig (lock_windows.go), so every run stops at configuration_invalid.
// The tests still compile here (go vet), but none of them runs on Windows.
func TestMain(m *testing.M) {
	fmt.Println("raidworker: Linux-only service (lock_windows.go); tests skipped on Windows")
	os.Exit(0)
}
