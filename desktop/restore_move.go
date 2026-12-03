package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Ported from the published 1.9.0 no-replace primitive; restore never retires data.
var restoreRename = func(root *os.Root, from, to string) error {
	if !filepath.IsAbs(root.Name()) || !filepath.IsLocal(from) || !filepath.IsLocal(to) {
		return fmt.Errorf("move is not inside the opened game root")
	}
	oldAbs, newAbs := filepath.Join(root.Name(), from), filepath.Join(root.Name(), to)
	// Revalidate both plain parents and their identity against the opened root.
	// Absolute paths passed to the OS must still name those validated entries.
	for _, path := range []string{from, to} {
		parent := filepath.Dir(path)
		abs := filepath.Join(root.Name(), parent)
		if err := appPlainDirectory(abs); err != nil {
			return err
		}
		bound, err := root.Lstat(parent)
		if err != nil {
			return err
		}
		current, err := os.Lstat(abs)
		if err != nil || !os.SameFile(bound, current) {
			return fmt.Errorf("move parent changed")
		}
	}
	bound, err := root.Lstat(from)
	if err != nil {
		return err
	}
	current, err := os.Lstat(oldAbs)
	if err != nil || !os.SameFile(bound, current) || (!current.IsDir() && !current.Mode().IsRegular()) {
		return fmt.Errorf("linked, special or changed move source")
	}
	if err := appRejectReparse(oldAbs); err != nil {
		return err
	}
	if _, err := root.Lstat(to); !os.IsNotExist(err) {
		return fmt.Errorf("destination already exists or is unreadable")
	}
	// This check is only diagnostic; the primitive MUST reject a destination
	// created after it, with no copy/delete or replacing-rename fallback.
	return restoreMoveNoReplace(oldAbs, newAbs)
}
var restoreMoveNoReplace = restorePlatformMoveNoReplace
