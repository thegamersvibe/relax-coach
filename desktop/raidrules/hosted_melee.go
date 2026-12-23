package raidrules

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The W3 melee cells (D1 = b) are a hosted cache of their own beside the
// snapshot cache: baseline-melee.json in HostedDir. An app that predates them
// never reads this file, and the snapshot it does read never carries them.
const hostedMeleeName = cfg.MeleeFileName

type meleeFS struct {
	fs.FS
	raw []byte
}

func (f meleeFS) ReadFile(name string) ([]byte, error) {
	if name == hostedMeleeName {
		return slices.Clone(f.raw), nil
	}
	return fs.ReadFile(f.FS, name)
}

// checkMelee is this app's own loader run on raw beside its built-in rules.
func checkMelee(raw []byte) (*cfg.MeleeBaseline, error) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		return nil, err
	}
	c, err := cfg.LoadFS(meleeFS{FS: root, raw: raw})
	if err != nil {
		return nil, err
	}
	if c.Melee == nil {
		return nil, errors.New("no melee cells loaded")
	}
	return c.Melee, nil
}

// HostedMeleeETag is the quoted sha256 of the melee cache, or "" for a cache
// this app does not accept (so the site sends the bytes again).
func HostedMeleeETag(dir string) string {
	b, ok := readRegular(filepath.Join(dir, hostedMeleeName), hostedBaselineMaxBytes)
	if !ok {
		return ""
	}
	if _, err := checkMelee(b); err != nil {
		return ""
	}
	return quotedHash(b)
}

// StoreHostedMelee keeps raw as the melee cache only if the loader accepts
// it, by the same complete-file rename as StoreHosted; a refused or failed
// write leaves the cache as it was. It returns the melee version.
func StoreHostedMelee(dir string, raw []byte) (string, error) {
	b, err := checkMelee(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrHostedRefused, err)
	}
	if err = writeCache(dir, hostedMeleeName, ".melee-*", raw); err != nil {
		return "", err
	}
	return b.Version, nil
}

func hostedMeleePath() string {
	dir, err := HostedDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, hostedMeleeName)
}

// withMelee lays the cached melee cells on c when the cache is a regular
// file the loader accepts against c's rules; otherwise c scores without them
// (a log line says why). It never fails because of the cache.
func withMelee(c *cfg.Config, path func() string) *cfg.Config {
	if path == nil {
		return c
	}
	name := path()
	if name == "" {
		return c
	}
	raw, ok := readRegular(name, hostedBaselineMaxBytes)
	if !ok {
		return c
	}
	out, err := c.WithMelee(raw)
	if err != nil {
		log.Print("hosted melee cells: the cached copy is not used; tanks are scored without melee cells")
		return c
	}
	return out
}
