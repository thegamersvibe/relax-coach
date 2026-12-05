//go:build !windows

package raidworker

import (
	"os"
	"path/filepath"
	"syscall"
)

func lockState(dir string) (func(), error) {
	// O_NOFOLLOW refuses a planted lock symlink. The dedicated state directory
	// must not be shared with an untrusted writer.
	fd, e := syscall.Open(filepath.Join(dir, "worker.lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, ErrLocal
	}
	f := os.NewFile(uintptr(fd), "worker.lock")
	if syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, ErrRetry
	}
	return func() { _ = syscall.Flock(fd, syscall.LOCK_UN); _ = f.Close() }, nil
}
