package raidrules

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The site's copy of the foreverlogs snapshot lives in the app's private data
// folder (beside config.json), never beside the exe.
const hostedName = "baseline-forever.json"

// ErrHostedRefused: a download this app's own loader does not accept. The
// cache is left exactly as it was.
var ErrHostedRefused = errors.New("hosted baseline refused")

// HostedDir is %AppData%\ForeverCoach\raid-baseline (os.UserConfigDir elsewhere).
func HostedDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "ForeverCoach", "raid-baseline"), nil
}

// snapshotFS serves candidate bytes as baseline-forever.json over the embedded
// rules, so a candidate is judged by the real loader (decodeForever with the
// shipped scoring config), not by a second reader.
type snapshotFS struct {
	fs.FS
	raw []byte
}

func (f snapshotFS) ReadFile(name string) ([]byte, error) {
	if name == hostedName {
		return slices.Clone(f.raw), nil
	}
	return fs.ReadFile(f.FS, name)
}

// loadSnapshotConfig is the loader every snapshot check runs. Tests replace it
// only to stand in for a released app's loader; production never does.
var loadSnapshotConfig = cfg.LoadFS

func checkSnapshot(raw []byte) (*cfg.ForeverBaseline, error) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		return nil, err
	}
	c, err := loadSnapshotConfig(snapshotFS{FS: root, raw: raw})
	if err != nil {
		return nil, err
	}
	if c.Forever == nil {
		return nil, errors.New("no snapshot loaded")
	}
	return c.Forever, nil
}

// hostedBaselineMaxBytes is the baseline cache's read limit: the site's cap
// for a baseline download (upload.BaselineMaxBytes), so every cache this app
// stored fits. The rules cache's limit is the reader's, cfg.HostedRulesMaxBytes.
const hostedBaselineMaxBytes = 256 << 10

// readRegular reads path only when it is a regular file (no link is followed)
// of at most limit bytes. It reads at most limit+1 bytes, so a huge damaged
// cache is never read whole.
func readRegular(path string, limit int) ([]byte, bool) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	return b, err == nil && len(b) <= limit
}

// HostedETag is the quoted sha256 of the cache, sent as If-None-Match. A cache
// this app no longer accepts (e.g. after an update) gets no tag, so the site
// sends the bytes again instead of a 304.
func HostedETag(dir string) string {
	b, ok := readRegular(filepath.Join(dir, hostedName), hostedBaselineMaxBytes)
	if !ok {
		return ""
	}
	if _, err := checkSnapshot(b); err != nil {
		return ""
	}
	return quotedHash(b)
}

func quotedHash(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// writeSnapshot is the only write of new cache bytes (a test seam for a failed write).
var writeSnapshot = func(f *os.File, raw []byte) error {
	_, err := f.Write(raw)
	return err
}

// StoreHosted keeps raw as the cache only if the loader accepts it. The cache
// is replaced by rename of a complete, synced temp file, so a refused or failed
// write never leaves a partial or corrupt cache. It returns the snapshot version.
func StoreHosted(dir string, raw []byte) (string, error) {
	b, err := checkSnapshot(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrHostedRefused, err)
	}
	if err = writeCache(dir, hostedName, ".baseline-*", raw); err != nil {
		return "", err
	}
	return b.Version, nil
}

// plainFolder admits dir, a folder in the app data folder, for a cache write
// or delete only when it is a plain folder: a link or junction there could
// send the write or delete outside the app data folder.
func plainFolder(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if st.Mode().Type() != fs.ModeDir {
		return errors.New("hosted cache folder " + filepath.Base(dir) + " is not a plain folder")
	}
	return nil
}

// writeCache replaces dir/name with raw by rename of a complete, synced 0600
// temp file in a 0700 folder; a cache that is not a regular file, or a folder
// that is not a plain folder, is refused.
func writeCache(dir, name, pattern string, raw []byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := plainFolder(dir); err != nil {
		return err
	}
	target := filepath.Join(dir, name)
	if st, err := os.Lstat(target); err == nil && !st.Mode().IsRegular() {
		return errors.New("hosted cache " + name + " is not a regular file")
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		err = writeSnapshot(f, raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return renameFile(f.Name(), target)
}

// renameFile and removeFile are the cache's only renames and removes (test
// seams for a file another process holds open).
var (
	renameFile = os.Rename
	removeFile = os.Remove
)

// snapshotDate is the snapshot date of a file the loader accepts.
func snapshotDate(path string, regularOnly bool) (string, bool) {
	var b []byte
	if regularOnly {
		var ok bool
		if b, ok = readRegular(path, hostedBaselineMaxBytes); !ok {
			return "", false
		}
	} else {
		var err error
		if b, err = os.ReadFile(path); err != nil {
			return "", false
		}
	}
	v, err := checkSnapshot(b)
	if err != nil {
		return "", false
	}
	return v.Date, true
}

// newerBaseline picks the newer usable snapshot by date. On the same date the
// hosted copy wins: it is the one every linked app shares. An unusable hosted
// cache is ignored; otherwise the file beside the exe is loaded exactly as before
// (including its refusal), so nothing changes for an app with no hosted copy.
func newerBaseline(hosted, beside string) string {
	h, ok := snapshotDate(hosted, true)
	if !ok {
		return beside
	}
	if b, ok := snapshotDate(beside, false); ok && b > h {
		return beside
	}
	return hosted
}
