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

// baselinePath: RELAX_RAID_BASELINE_PATH (tests), else the newer of the hosted
// cache and the file beside the exe (newerBaseline), else nothing on disk.
func baselinePath() (string, error) {
	if path := os.Getenv("RELAX_RAID_BASELINE_PATH"); path != "" {
		return path, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	beside := filepath.Join(filepath.Dir(exe), "rules", "raid", "baseline-forever.json")
	dir, err := HostedDir()
	if err != nil {
		return beside, nil
	}
	return newerBaseline(filepath.Join(dir, hostedName), beside), nil
}
