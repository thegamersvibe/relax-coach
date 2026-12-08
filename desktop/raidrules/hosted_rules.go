package raidrules

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The officers' raid rules, as last downloaded and accepted, live in the app's
// private data folder beside the hosted baseline cache.
const hostedRulesName = "raid-prep-rules.json"

// ErrHostedRulesRefused: a document this app's own loader does not accept
// with the built-in files. The cache is left exactly as it was.
var ErrHostedRulesRefused = cfg.ErrHostedRulesRefused

// HostedRulesDir is %AppData%\ForeverCoach\raid-rules (os.UserConfigDir elsewhere).
func HostedRulesDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "ForeverCoach", "raid-rules"), nil
}

// checkRules judges a document by the real loader: the embedded rules with
// the document laid over them (cfg.LoadHostedFS), not by a second reader.
func checkRules(raw []byte) (*cfg.Config, error) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		return nil, err
	}
	return cfg.LoadHostedFS(root, raw)
}

// HostedRulesETag is the quoted sha256 of the cache, sent as If-None-Match.
// A cache this app no longer accepts gets no tag, so the site sends the bytes.
func HostedRulesETag(dir string) string {
	b, ok := readRegular(filepath.Join(dir, hostedRulesName))
	if !ok {
		return ""
	}
	if _, err := checkRules(b); err != nil {
		return ""
	}
	return quotedHash(b)
}

// StoreHostedRules keeps raw as the cache only if the loader accepts it, by
// rename of a complete, synced temp file. It returns the document's revision.
func StoreHostedRules(dir string, raw []byte) (int64, error) {
	c, err := checkRules(raw)
	if err != nil {
		if errors.Is(err, ErrHostedRulesRefused) {
			return 0, err
		}
		return 0, fmt.Errorf("%w: %w", ErrHostedRulesRefused, err)
	}
	if err = writeCache(dir, hostedRulesName, ".rules-*", raw); err != nil {
		return 0, err
	}
	return c.RulesSource().Revision, nil
}

// ClearHostedRules removes the cache (the site has no saved rules). A missing
// cache is not an error; anything there that is not a regular file is left.
func ClearHostedRules(dir string) error {
	path := filepath.Join(dir, hostedRulesName)
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("hosted raid rules cache is not a regular file")
	}
	return os.Remove(path)
}

// hostedRulesPath is the cache file the config load lays over the built-in files.
func hostedRulesPath() (string, error) {
	dir, err := HostedRulesDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hostedRulesName), nil
}

// loadWithRules loads root with the cached officers' rules laid over it when
// the cache is a regular file the loader accepts; otherwise (no cache, a path
// error, a refusal) it loads root alone. It never fails because of the cache.
func loadWithRules(root fs.FS, path func() (string, error)) (*cfg.Config, error) {
	if path != nil {
		if name, err := path(); err == nil {
			if raw, ok := readRegular(name); ok {
				c, err := cfg.LoadHostedFS(root, raw)
				if err == nil {
					return c, nil
				}
				log.Print("hosted raid rules: the cached copy is not used; scoring with the built-in rules")
			}
		}
	}
	return cfg.LoadFS(root)
}
