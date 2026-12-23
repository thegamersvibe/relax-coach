package cfg_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The refusal strings of the two file guards.
const (
	flBossRefusal   = ".source: expected foreverlogs in a Forever Logs file"
	wclEmptyBosses  = "bosses: a Warcraft Logs file needs at least one boss"
	wclEmptyCells   = "cells: a Warcraft Logs file needs at least one cell"
	shippedFLEnvVar = "RELAX_FL_BASELINES"
)

// A Forever Logs file (damageMode standard) that marks any boss warcraftlogs
// is refused: its cells would be written into nights as Warcraft Logs
// numbers although they were measured in the Forever Logs damage mode. Every
// position is refused with that boss's index; absent and foreverlogs bosses
// still load.
func TestForeverForeverLogsFileRefusesWarcraftLogsBoss(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		marks []int
		first int
	}{
		{name: "first boss", marks: []int{0}, first: 0},
		{name: "middle boss", marks: []int{1}, first: 1},
		{name: "last boss", marks: []int{2}, first: 2},
		{name: "every boss", marks: []int{0, 1, 2}, first: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) {
				for _, i := range tc.marks {
					foreverBoss(v, i)["source"] = "warcraftlogs"
				}
			})
			want := fmt.Sprintf("bosses[%d]%s", tc.first, flBossRefusal)
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("want %q, got %v", want, err)
			}
		})
	}
	for name, change := range map[string]func(map[string]any){
		"absent sources":      func(map[string]any) {},
		"foreverlogs sources": func(v map[string]any) { foreverBoss(v, 0)["source"] = "foreverlogs" },
	} {
		t.Run("accepted "+name, func(t *testing.T) {
			c, err := foreverEdit(t, change)
			if err != nil || c.Forever == nil || c.Forever.Source.Name != "Forever Logs" {
				t.Fatalf("Forever Logs file refused: %v", err)
			}
		})
	}
}

// A Warcraft Logs file with no bosses or no cells is refused: stored as the
// cache it would drop every outside comparison at once, so the app keeps the
// file it has. The bosses check comes first.
func TestForeverWarcraftLogsFileEmptyRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(map[string]any)
		want   string
	}{
		"no bosses and no cells": {func(v map[string]any) { v["bosses"] = []any{}; v["cells"] = []any{} }, wclEmptyBosses},
		"bosses but no cells":    {func(v map[string]any) { v["cells"] = []any{} }, wclEmptyCells},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) { wclFile(v); tc.change(v) })
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	// Positive control: one boss with one cell is enough.
	c, err := foreverEdit(t, func(v map[string]any) {
		wclFile(v)
		v["bosses"] = v["bosses"].([]any)[:1]
		v["cells"] = v["cells"].([]any)[:1]
	})
	if err != nil || c.Forever == nil || len(c.Forever.Bosses) != 1 || len(c.Forever.Cells) != 1 {
		t.Fatalf("one boss, one cell refused: %v", err)
	}
}

// The Forever Logs files the site has served (2026-12-06.1 and 2026-12-11.1)
// mark no boss warcraftlogs and still load with the guards. The files are
// private, so they are named by RELAX_FL_BASELINES (a path list) and the test
// skips without it.
func TestForeverShippedForeverLogsFilesStillLoad(t *testing.T) {
	t.Parallel()
	list := os.Getenv(shippedFLEnvVar)
	if list == "" {
		t.Skipf("%s is not set: no shipped Forever Logs files to load (they are never committed)", shippedFLEnvVar)
	}
	for _, path := range filepath.SplitList(list) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("sha256 %x (%d bytes)", sha256.Sum256(raw), len(raw))
			files := mapConfig(t)
			files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
			c, err := cfg.LoadFS(files)
			if err != nil {
				t.Fatalf("shipped Forever Logs file refused: %v", err)
			}
			f := c.Forever
			if f == nil || f.Source.Name != "Forever Logs" || len(f.Bosses) == 0 {
				t.Fatalf("not a Forever Logs file: %+v", f)
			}
			for _, b := range f.Bosses {
				if b.Source == cfg.ForeverSourceWarcraftLogs {
					t.Fatalf("boss %d marked warcraftlogs", b.BossID)
				}
			}
			t.Logf("version %s: %d bosses, %d cells", f.Version, len(f.Bosses), len(f.Cells))
		})
	}
}
