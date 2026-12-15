//go:build !windows

package main

// Only Windows refuses a replace because another handle is open.
func configReplaceBusy(error) bool { return false }
