package cfg_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// A snapshot's version date (before the dot) is the day it was fetched: a
// version dated another day than source.fetchedUtc is refused, as the site's
// reader refuses it.
func TestForeverVersionDateMustBeTheFetchedDate(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		version, fetched string
		ok               bool
	}{
		"same day":        {"2026-01-05.2", "2026-01-05", true},
		"version later":   {"2026-01-06.1", "2026-01-05", false},
		"version earlier": {"2026-01-04.1", "2026-01-05", false},
	} {
		files := foreverFiles(t)
		var v map[string]any
		if err := json.Unmarshal(files["baseline-forever.json"].Data, &v); err != nil {
			t.Fatal(err)
		}
		v["version"], v["date"] = tc.version, tc.fetched
		v["source"].(map[string]any)["fetchedUtc"] = tc.fetched
		b, _ := json.Marshal(v)
		files["baseline-forever.json"].Data = b
		c, err := cfg.LoadFS(files)
		if tc.ok {
			if err != nil || c.Forever == nil || c.Forever.Version != tc.version {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if c != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "version: date differs from source.fetchedUtc") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
