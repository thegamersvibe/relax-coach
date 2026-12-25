package score_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

type loadedRules struct {
	once sync.Once
	c    *cfg.Config
	err  error
}

var rulesByContent sync.Map // sha256 of every input byte -> *loadedRules

// loadRules is cfg.LoadFS (hosted nil) or cfg.LoadHostedFS, run once for each
// distinct set of input bytes in a test binary. Many cases build the same
// edited rules again; a different byte in any file is a different load.
// Callers must take a Snapshot, so an edit stays in its own test.
func loadRules(t *testing.T, files fs.FS, hosted []byte) (*cfg.Config, error) {
	t.Helper()
	h := sha256.New()
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() { // the loader refuses an eras folder without an index
			fmt.Fprintf(h, "%q dir;", name)
			return nil
		}
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q %d\n", name, len(b))
		h.Write(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(h, "hosted %t %d\n", hosted != nil, len(hosted))
	h.Write(hosted)
	v, _ := rulesByContent.LoadOrStore([sha256.Size]byte(h.Sum(nil)), &loadedRules{})
	r := v.(*loadedRules)
	r.once.Do(func() {
		if hosted != nil {
			r.c, r.err = cfg.LoadHostedFS(files, hosted)
		} else {
			r.c, r.err = cfg.LoadFS(files)
		}
	})
	return r.c, r.err
}
