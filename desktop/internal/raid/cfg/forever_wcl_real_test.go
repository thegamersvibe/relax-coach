package cfg_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// realWCLBaselineEnv names a private Warcraft Logs baseline file on disk. The
// file is never committed (it is private data); the test skips without it.
const realWCLBaselineEnv = "RELAX_WCL_BASELINE"

// The real Warcraft Logs baseline file loads through the app's own loader
// beside the seed rules: the Warcraft Logs pair, damageMode all-enemies, every
// boss on warcraftlogs, and every usable cell resolves with the file's date.
// It prints the file's sha256 so a run names the exact bytes it checked.
func TestForeverRealWarcraftLogsFileLoads(t *testing.T) {
	t.Parallel()
	path := os.Getenv(realWCLBaselineEnv)
	if path == "" {
		t.Skipf("%s is not set: no private Warcraft Logs baseline file to load (the file is never committed)", realWCLBaselineEnv)
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s=%s is absent: no private Warcraft Logs baseline file to load", realWCLBaselineEnv, path)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("real Warcraft Logs baseline sha256 %x (%d bytes)", sha256.Sum256(raw), len(raw))

	files := mapConfig(t)
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatalf("the loader refuses the real Warcraft Logs file: %v", err)
	}
	f := c.Forever
	if f == nil {
		t.Fatal("no baseline loaded")
	}
	if f.Source.Name != "Warcraft Logs" || f.Source.Filters.DamageMode != "all-enemies" {
		t.Fatalf("source = %q, damageMode = %q", f.Source.Name, f.Source.Filters.DamageMode)
	}
	if len(f.Bosses) == 0 || len(f.Cells) == 0 {
		t.Fatalf("empty file: %d bosses, %d cells", len(f.Bosses), len(f.Cells))
	}
	encounter := map[int64]int64{}
	for _, b := range f.Bosses {
		if got := c.ForeverSource(b.BossID); got != cfg.ForeverSourceWarcraftLogs {
			t.Fatalf("boss %d source = %q", b.BossID, got)
		}
		if b.EncounterID != nil {
			encounter[b.BossID] = *b.EncounterID
		}
	}

	// Every usable cell (at or above the threshold, a known profile, a positive
	// median, on a boss with an encounter scoring does not exclude) resolves to
	// itself with the file's date.
	if c.Scoring.ForeverBaseline == nil {
		t.Fatal("scoring has no forever_baseline policy")
	}
	excluded := map[int64]bool{}
	for _, id := range c.Scoring.ForeverBaseline.ExcludedEncounters {
		excluded[id] = true
	}
	var raw1 struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &raw1); err != nil {
		t.Fatal(err)
	}
	resolved := 0
	for _, cell := range f.Cells {
		enc, ok := encounter[cell.BossID]
		if !ok || excluded[enc] || cell.Entries < int64(c.Scoring.ForeverBaseline.MinEntries) || cell.Profile == nil || cell.Median <= 0 {
			continue
		}
		if _, known := c.Profile(*cell.Profile); !known {
			continue
		}
		got, date, ok := c.ForeverCell(enc, *cell.Profile, cell.Metric)
		if !ok {
			t.Fatalf("cell %d/%s/%s does not resolve", enc, *cell.Profile, cell.Metric)
		}
		if got.BossID != cell.BossID || got.Median != cell.Median || got.P75 != cell.P75 || got.Entries != cell.Entries {
			t.Fatalf("cell %d/%s/%s = %+v, want %+v", enc, *cell.Profile, cell.Metric, got, cell)
		}
		if date == "" || date != f.Date {
			t.Fatalf("cell %d/%s/%s has no date", enc, *cell.Profile, cell.Metric)
		}
		resolved++
	}
	if resolved == 0 {
		t.Fatal("no cell resolves")
	}
	t.Logf("version %s: %d bosses, %d cells, %d resolve at min_entries %d", raw1.Version, len(f.Bosses), len(f.Cells), resolved, c.Scoring.ForeverBaseline.MinEntries)
}
