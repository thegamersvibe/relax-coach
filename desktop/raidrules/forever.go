package raidrules

import (
	"io/fs"
	"os"
	"path/filepath"
)

// A single optional file overrides no embedded scoring rules. Both the absence
// and the first error are cached for this process; restart after replacing it.
type baselineFS struct {
	fs.FS
	path string
}

func (f baselineFS) Open(name string) (fs.File, error) {
	if name == "baseline-forever.json" {
		return os.Open(f.path)
	}
	return f.FS.Open(name)
}
func baselinePath() (string, error) {
	if path := os.Getenv("RELAX_RAID_BASELINE_PATH"); path != "" {
		return path, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), "rules", "raid", "baseline-forever.json"), nil
}
