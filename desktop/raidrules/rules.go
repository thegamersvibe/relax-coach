// Package raidrules holds the raid rules compiled into the exe. It is a small
// package of its own so the byte check and cache tests build quickly.
package raidrules

import (
	"embed"
	"io/fs"
	"sync"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The generated copy is committed; go test checks it against rules/raid before
// regeneration. One app release has one raid config; only the optional private baseline is on disk.
//
//go:generate python3 ../../scripts/gen_raid_rules.py
//go:embed all:raid_rules
var embedded embed.FS

// Config retains the first load error as well as success. Startup primes it;
// callers get detached snapshots so page projections cannot edit the cache.
//
// The officers' hosted raid rules, when cached and accepted, are laid over the
// embedded files (loadWithRules); otherwise the embedded files score alone.
var Config = cachedWithRules(embedded, baselinePath, hostedRulesPath)

func cached(files fs.FS) func() (cfg.Config, error) {
	return cachedWithBaseline(files, nil)
}
func cachedWithBaseline(files fs.FS, path func() (string, error)) func() (cfg.Config, error) {
	return cachedWithRules(files, path, nil)
}
func cachedWithRules(files fs.FS, path, rules func() (string, error)) func() (cfg.Config, error) {
	once := sync.OnceValues(func() (*cfg.Config, error) {
		root, err := fs.Sub(files, "raid_rules")
		if err != nil {
			return nil, err
		}
		if path != nil {
			name, err := path()
			if err != nil {
				return nil, err
			}
			root = baselineFS{FS: root, path: name}
		}
		return loadWithRules(root, rules)
	})
	return func() (cfg.Config, error) {
		c, err := once()
		if err != nil {
			return cfg.Config{}, err
		}
		return c.Snapshot(), nil
	}
}
