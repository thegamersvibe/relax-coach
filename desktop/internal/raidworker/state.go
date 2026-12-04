package raidworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type state struct {
	dir     string
	pending map[string]bool
}

func openState(dir string) (*state, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, ErrLocal
	}
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, ErrLocal
	}
	s := &state{dir: dir, pending: map[string]bool{}}
	b, e := readRegular(filepath.Join(dir, "pending.json"), 128<<10)
	if os.IsNotExist(e) {
		return s, nil
	}
	if e != nil || len(b) > 128<<10 || json.Unmarshal(b, &s.pending) != nil {
		return nil, ErrLocal
	}
	for h := range s.pending {
		if !validHash(h) {
			return nil, ErrLocal
		}
	}
	return s, nil
}
func (s *state) save() error {
	b, e := json.Marshal(s.pending)
	if e != nil {
		return ErrLocal
	}
	f, e := os.CreateTemp(s.dir, ".journal-")
	if e != nil {
		return ErrLocal
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil {
		return ErrLocal
	}
	if os.Rename(name, filepath.Join(s.dir, "pending.json")) != nil {
		return ErrLocal
	}
	d, e := os.Open(s.dir)
	if e != nil {
		return ErrLocal
	}
	defer d.Close()
	if d.Sync() != nil {
		return ErrLocal
	}
	return nil
}

// Called only under the process lock. Crash residue is owned temporary work,
// never operator-provided packs, credentials, or arbitrary state-dir files.
func (s *state) clean() error {
	entries, e := os.ReadDir(s.dir)
	if e != nil {
		return ErrLocal
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "work-") {
			if os.RemoveAll(filepath.Join(s.dir, entry.Name())) != nil {
				return ErrLocal
			}
		}
	}
	return nil
}
