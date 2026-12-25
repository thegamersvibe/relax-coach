package cfg_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// activityCell is a made-up share cell on the synthetic boss.
func activityCell(metric string, edit func(map[string]any)) map[string]any {
	c := map[string]any{"bossId": 42, "metric": metric, "class": "WARRIOR", "spec": "Fury", "profile": "WARRIOR.fury", "median": 0.6, "p75": 0.65, "p90": 0.7, "entries": 15}
	if edit != nil {
		edit(c)
	}
	return c
}

func addCells(v map[string]any, cells ...map[string]any) {
	for _, c := range cells {
		v["cells"] = append(v["cells"].([]any), c)
	}
}

// Both share metrics load in a Warcraft Logs file, beside dps and hps, with
// the top tenth and the pooled mark.
func TestActivityCellsLoad(t *testing.T) {
	t.Parallel()
	c, err := foreverEdit(t, func(v map[string]any) {
		wclFile(v)
		addCells(v, activityCell("activity", nil), activityCell("activity_need", func(c map[string]any) { c["median"], c["p75"], c["p90"], c["pooled"] = 0.5, 1, 1, true }))
	})
	if err != nil {
		t.Fatalf("share cells refused: %v", err)
	}
	for metric, want := range map[string][2]float64{"activity": {0.6, 0.7}, "activity_need": {0.5, 1}} {
		cell, _, ok := c.ForeverCell(3062, "WARRIOR.fury", metric)
		if !ok || cell.Median != want[0] || cell.P90 == nil || *cell.P90 != want[1] || (cell.Pooled != nil && *cell.Pooled) != (metric == "activity_need") {
			t.Fatalf("%s: cell=%+v ok=%v", metric, cell, ok)
		}
		// A caller's edit never reaches the validated numbers.
		*cell.P90 = 0
		if again, _, _ := c.ForeverCell(3062, "WARRIOR.fury", metric); *again.P90 != want[1] {
			t.Fatalf("%s: the returned cell shares its top with the file", metric)
		}
	}
}

func TestActivityCellsRefused(t *testing.T) {
	t.Parallel()
	set := func(key string, value any) func(map[string]any) {
		return func(c map[string]any) { c[key] = value }
	}
	for name, tc := range map[string]struct {
		metric string
		fl     bool
		edit   func(map[string]any)
		want   string
	}{
		"forever_logs_file":      {"activity", true, nil, ".metric: activity needs a Warcraft Logs file"},
		"forever_logs_file_need": {"activity_need", true, nil, ".metric: activity_need needs a Warcraft Logs file"},
		"no_p90":                 {"activity", false, func(c map[string]any) { delete(c, "p90") }, ".p90: "},
		"no_p90_need":            {"activity_need", false, func(c map[string]any) { delete(c, "p90") }, ".p90: "},
		"p90_under_p75":          {"activity", false, set("p90", 0.64), ".p90: "},
		"p90_above_one":          {"activity", false, set("p90", 1.01), ".p90: "},
		"percent_not_share":      {"activity", false, func(c map[string]any) { c["median"], c["p75"], c["p90"] = 60, 65, 70 }, ".p90: "},
		"zero_median":            {"activity", false, set("median", 0), ".median: "},
		"p90_on_dps":             {"dps", false, nil, ".p90: "},
		"p90_on_hps":             {"hps", false, nil, ".p90: "},
		"pooled_on_dps":          {"dps", false, func(c map[string]any) { delete(c, "p90"); c["pooled"] = false }, ".pooled: "},
		"null_p90":               {"activity", false, set("p90", nil), ".p90: "},
		"null_pooled":            {"activity", false, set("pooled", nil), ".pooled: "},
		"unknown_metric":         {"activity_all", false, nil, ".metric: unknown metric"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) {
				if !tc.fl {
					wclFile(v)
				}
				cell := activityCell(tc.metric, tc.edit)
				cell["class"], cell["spec"], cell["profile"] = "ROGUE", "Combat", "ROGUE.combat"
				addCells(v, cell)
			})
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "cells[4]"+tc.want) {
				t.Fatalf("want cells[4]%s, got %v", tc.want, err)
			}
		})
	}
}

// Every rank of the 15 player channel spells is held, not only the ranks one
// log happened to show.
func TestActivityChannelsEveryRank(t *testing.T) {
	t.Parallel()
	c, err := cfg.Load(seedDir)
	if err != nil {
		t.Fatal(err)
	}
	have := map[int64]bool{}
	for _, id := range c.Snapshot().ClassSpells.ActivityChannels {
		have[id] = true
	}
	for spell, ids := range map[string][]int64{
		"Blizzard": {10, 6141, 8427, 10185, 10186, 10187}, "Drain Life": {689, 699, 709, 7651, 11699, 11700},
		"Tranquility": {740, 8918, 9862, 9863}, "First Aid": {746, 1159, 3267, 3268, 7926, 7927, 10838, 10839, 18608, 18610},
		"Health Funnel": {755, 3698, 3699, 3700, 11693, 11694, 11695}, "Drain Soul": {1120, 8288, 8289, 11675},
		"Volley": {1510, 14294, 14295}, "Hellfire": {1949, 11683, 11684}, "Drain Mana": {5138, 6226, 11703, 11704},
		"Arcane Missiles": {5143, 5144, 5145, 8416, 8417, 10211, 10212, 25345}, "Rain of Fire": {5740, 6219, 11677, 11678},
		"Evocation": {12051}, "Mind Flay": {15407, 17311, 17312, 17313, 17314, 18807}, "Hurricane": {16914, 17401, 17402}, "Wrack": {1316697},
	} {
		for _, id := range ids {
			if !have[id] {
				t.Errorf("%s: %d is not an activity channel", spell, id)
			}
			delete(have, id)
		}
	}
	if len(have) != 0 {
		t.Errorf("ids outside the 15 spells: %v", have)
	}
}
