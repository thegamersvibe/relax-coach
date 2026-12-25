package cfg_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// foreverEdit loads the synthetic snapshot after change edits its JSON.
func foreverEdit(t *testing.T, change func(map[string]any)) (*cfg.Config, error) {
	t.Helper()
	files := foreverFiles(t)
	var v map[string]any
	if err := json.Unmarshal(files["baseline-forever.json"].Data, &v); err != nil {
		t.Fatal(err)
	}
	change(v)
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"].Data = b
	return cfg.LoadFS(files)
}

func foreverBoss(v map[string]any, i int) map[string]any {
	return v["bosses"].([]any)[i].(map[string]any)
}

// A boss may name where its cells come from: foreverlogs (the default when the
// key is absent) or warcraftlogs. Nothing else, in any spelling, is accepted.
// A warcraftlogs boss loads only in a Warcraft Logs file, where every boss
// names it (a Forever Logs file with one is refused:
// TestForeverForeverLogsFileRefusesWarcraftLogsBoss).
func TestForeverBossSourceAttribution(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		value  any
		absent bool
		want   string
		others string
	}{
		{name: "absent", absent: true, want: "foreverlogs", others: "foreverlogs"},
		{name: "foreverlogs", value: "foreverlogs", want: "foreverlogs", others: "foreverlogs"},
		{name: "warcraftlogs", value: "warcraftlogs", want: "warcraftlogs", others: "warcraftlogs"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, err := foreverEdit(t, func(v map[string]any) {
				if test.value == "warcraftlogs" {
					wclFile(v)
				}
				if !test.absent {
					foreverBoss(v, 0)["source"] = test.value
				}
			})
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if got := c.ForeverSource(42); got != test.want {
				t.Fatalf("ForeverSource(42) = %q, want %q", got, test.want)
			}
			cell, date, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps")
			if !ok || cell.BossID != 42 || cell.Median != 200 || date != "2026-01-02" {
				t.Fatalf("cell=%+v date=%q ok=%v", cell, date, ok)
			}
			// The other bosses keep the file's own source.
			if got := c.ForeverSource(43); got != test.others {
				t.Fatalf("ForeverSource(43) = %q", got)
			}
			if got := c.ForeverSource(999); got != "" {
				t.Fatalf("unknown boss source = %q", got)
			}
		})
	}
	for name, value := range map[string]any{
		"empty":           "",
		"case":            "WarcraftLogs",
		"hyphen":          "warcraft-logs",
		"night label":     "forever-logs",
		"short":           "wcl",
		"spaced":          " warcraftlogs",
		"display name":    "Warcraft Logs",
		"other provider":  "guild",
		"null":            nil,
		"number":          1,
		"bool":            true,
		"object":          map[string]any{"name": "warcraftlogs"},
		"list":            []any{"warcraftlogs"},
		"forever display": "Forever Logs",
	} {
		t.Run("refused "+name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) { foreverBoss(v, 0)["source"] = value })
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) {
				t.Fatalf("source %#v admitted: %v", value, err)
			}
		})
	}
	t.Run("refused key case", func(t *testing.T) {
		got, err := foreverEdit(t, func(v map[string]any) { foreverBoss(v, 0)["Source"] = "warcraftlogs" })
		if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) {
			t.Fatalf("Source admitted: %v", err)
		}
	})
	t.Run("no snapshot", func(t *testing.T) {
		files := foreverFiles(t)
		delete(files, "baseline-forever.json")
		c, err := cfg.LoadFS(files)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.ForeverSource(42); got != "" {
			t.Fatalf("source without a snapshot = %q", got)
		}
	})
}

// Attribution is per boss only, and it loosens nothing else: the file-level
// source, the configured threshold, the snapshot threshold refusal, damage
// mode, boss/encounter checks and cell checks all still apply to a
// warcraftlogs boss.
func TestForeverBossSourceKeepsEveryCheck(t *testing.T) {
	t.Parallel()
	wcl := wclFile
	refusals := map[string]func(map[string]any){
		"cell source key":     func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["source"] = "warcraftlogs" },
		"root source string":  func(v map[string]any) { v["source"] = "warcraftlogs" },
		"file source name":    func(v map[string]any) { v["source"].(map[string]any)["name"] = "Forever Logs" },
		"file source url":     func(v map[string]any) { v["source"].(map[string]any)["url"] = "https://www.warcraftlogs.com/" },
		"snapshot threshold":  func(v map[string]any) { v["min_entries"] = 15 },
		"damage mode":         func(v map[string]any) { v["source"].(map[string]any)["filters"].(map[string]any)["damageMode"] = "all" },
		"duplicate encounter": func(v map[string]any) { foreverBoss(v, 2)["encounterId"] = 3062 },
		"negative median":     func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["median"] = -1 },
		"p75 below median":    func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["p75"] = 1 },
		"unknown boss cell":   func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["bossId"] = 999 },
		"unknown profile":     func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["profile"] = "WARRIOR.unknown" },
		"duplicate cell":      func(v map[string]any) { v["cells"] = append(v["cells"].([]any), v["cells"].([]any)[0]) },
	}
	for name, change := range refusals {
		t.Run(name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) { wcl(v); change(v) })
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) {
				t.Fatalf("warcraftlogs boss loosened %s: %v", name, err)
			}
		})
	}
	t.Run("thin cell", func(t *testing.T) {
		c, err := foreverEdit(t, func(v map[string]any) {
			wcl(v)
			v["cells"].([]any)[0].(map[string]any)["entries"] = 14
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps"); ok {
			t.Fatal("a warcraftlogs cell below min_entries was used")
		}
	})
	t.Run("excluded encounter", func(t *testing.T) {
		c, err := foreverEdit(t, wcl)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, ok := c.ForeverCell(3063, "WARRIOR.fury", "dps"); ok {
			t.Fatal("a warcraftlogs cell on the excluded encounter was used")
		}
	})
}

// A merged file (one boss from each provider) is refused: a Forever Logs file
// that adds a warcraftlogs boss fails at that boss. A Warcraft Logs file with
// an added Hyjal boss (Ancient of Decay, encounter 3344 from the provider's
// encounter catalogue) loads, and each boss is looked up by its own id.
func TestForeverMergedProviders(t *testing.T) {
	t.Parallel()
	hyjal := func(v map[string]any) {
		v["bosses"] = append(v["bosses"].([]any), map[string]any{
			"bossId": 250076, "name": "Ancient of Decay", "kills": 420, "encounterId": 3344, "source": "warcraftlogs",
		})
		v["cells"] = append(v["cells"].([]any), map[string]any{
			"bossId": 250076, "metric": "dps", "class": "WARRIOR", "spec": "Fury", "profile": "WARRIOR.fury",
			"median": 400, "p75": 450, "entries": 25,
		})
	}
	got, err := foreverEdit(t, func(v map[string]any) {
		foreverBoss(v, 0)["source"] = "foreverlogs"
		hyjal(v)
	})
	if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || err == nil || !strings.Contains(err.Error(), "bosses[3].source: expected foreverlogs in a Forever Logs file") {
		t.Fatalf("merged Forever Logs file admitted: %v", err)
	}
	c, err := foreverEdit(t, func(v map[string]any) { wclFile(v); hyjal(v) })
	if err != nil {
		t.Fatal(err)
	}
	if got := c.ForeverSource(250076); got != "warcraftlogs" {
		t.Fatalf("ForeverSource(250076) = %q", got)
	}
	if got := c.ForeverSource(999); got != "" {
		t.Fatalf("unknown boss source = %q", got)
	}
	if cell, _, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps"); !ok || cell.BossID != 42 || cell.Median != 200 {
		t.Fatalf("boss 42 cell %+v ok=%v", cell, ok)
	}
	if cell, _, ok := c.ForeverCell(3344, "WARRIOR.fury", "dps"); !ok || cell.BossID != 250076 || cell.Median != 400 {
		t.Fatalf("Hyjal cell %+v ok=%v", cell, ok)
	}
	// Detached: editing a snapshot copy never changes the loaded attribution.
	view := c.Snapshot()
	view.Forever.Bosses[len(view.Forever.Bosses)-1].Source = "foreverlogs"
	if got := c.ForeverSource(250076); got != "warcraftlogs" {
		t.Fatalf("snapshot alias: %q", got)
	}
}
