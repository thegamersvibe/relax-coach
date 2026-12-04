//go:build windows

package raidworker

// This service is a Linux one-shot, not a desktop background uploader.
func lockState(string) (func(), error) { return nil, ErrConfig }
