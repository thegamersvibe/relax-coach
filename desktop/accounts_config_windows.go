//go:build windows

package main

import (
	"errors"

	"golang.org/x/sys/windows"
)

// configReplaceBusy: another handle on config.json blocks the replace.
func configReplaceBusy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
