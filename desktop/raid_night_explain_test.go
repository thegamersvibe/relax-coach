package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raidworker"
)

func TestNightExplainGoldenStoredEqualsLive(t *testing.T) {
	path, _ := syntheticNightFile(t, 6<<20, 60, 0)
	raw := readFile(t, path)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, false)
	if err != nil {
		t.Fatal(err)
	}
	workers, err := raidworker.Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil {
		t.Fatal(err)
	}
	checked, lines := 0, 0
	for _, p := range pages {
		if len(p.NightFile.Bytes) == 0 {
			continue
		}
		if dir := os.Getenv("NIGHT_EXPLAIN_FIXTURE_OUT"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "night-explain.json"), p.NightFile.Bytes, 0600); err != nil {
				t.Fatal(err)
			}
		}
		var file struct {
			NightID string
			Players map[string]struct{ Explain *struct{ Why, Next []string } }
		}
		if err := json.Unmarshal(p.NightFile.Bytes, &file); err != nil {
			t.Fatal(err)
		}
		rows := append(append(append([]raidPlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...)
		for _, row := range rows {
			checked++
			v, ok := file.Players[row.Name]
			if !ok {
				t.Fatal("missing player")
			}
			if len(row.Why)+len(row.Next) == 0 {
				if v.Explain != nil {
					t.Error("empty explain must be omitted")
				}
				continue
			}
			lines += len(row.Why) + len(row.Next)
			if v.Explain == nil {
				t.Error("live EXPLAIN missing from night file")
				continue
			}
			if !slices.Equal(v.Explain.Why, row.Why) || !slices.Equal(v.Explain.Next, row.Next) {
				t.Error("stored != live")
			}
		}
		found := false
		for _, w := range workers {
			if w.NightID == file.NightID {
				found = true
				if !bytes.Equal(w.Night.Bytes, p.NightFile.Bytes) {
					t.Error("worker != app canonical night")
				}
			}
		}
		if !found {
			t.Error("worker missing night")
		}
	}
	if checked == 0 || lines == 0 {
		t.Fatalf("vacuous fixture: players=%d lines=%d", checked, lines)
	}
	t.Logf("players=%d live lines=%d", checked, lines)
}
