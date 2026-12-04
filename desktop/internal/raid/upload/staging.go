package upload

import (
	"errors"
	"os"
	"strings"
)

// Startup owns only staging/raw-* directories, never source or adjacent files.
// Root-relative operations refuse traversal outside the app-owned directory.
func cleanCrashStaging(dir string) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("Could not inspect upload staging.")
	}
	defer root.Close()
	st, err := root.Lstat("staging")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return errors.New("Upload staging is not a private directory.")
	}
	staged, err := root.OpenRoot("staging")
	if err != nil {
		return errors.New("Could not inspect upload staging.")
	}
	defer staged.Close()
	file, err := staged.Open(".")
	if err != nil {
		return errors.New("Could not inspect upload staging.")
	}
	entries, err := file.ReadDir(-1)
	_ = file.Close()
	if err != nil {
		return errors.New("Could not inspect upload staging.")
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "raw-") {
			if err = staged.RemoveAll(entry.Name()); err != nil {
				return errors.New("Could not clear interrupted upload staging.")
			}
		}
	}
	return nil
}
