package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// pipeline.Build is the worker/server entry. With the app's options it must
// publish exactly the night file and packs the app's own read builds.
func TestRaidPipelineBuildIsTheAppRead(t *testing.T) {
	t.Parallel() // only reads package state; the tests that swap it are serial and restore it first
	path, _ := syntheticNightFile(t, 6<<20, 60, 0)
	raw := readFile(t, path)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
	if err != nil {
		t.Fatal(err)
	}
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, c, raidPipelineOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(nights) != len(pages) || len(nights) != 1 {
		t.Fatalf("Build gave %d runs, the app read %d; want 1", len(nights), len(pages))
	}
	n, p := nights[0], pages[0]
	if n.Status != pipeline.StatusPublished || n.Kind != model.RunRaid || n.PackError != "" || n.Error != "" {
		t.Fatalf("status=%q kind=%v packError=%q error=%q", n.Status, n.Kind, n.PackError, n.Error)
	}
	if n.File.Name != p.NightFile.Name || !bytes.Equal(n.File.Bytes, p.NightFile.Bytes) {
		t.Fatal("Build's night file differs from the app read's")
	}
	if len(n.Packs) != 2 || len(n.Packs) != len(p.BrowsePacks) {
		t.Fatalf("Build gave %d packs, the app read %d; want 2", len(n.Packs), len(p.BrowsePacks))
	}
	for i, pack := range n.Packs {
		want := p.BrowsePacks[i]
		if pack.NightID != want.NightID || !bytes.Equal(pack.Manifest, want.Manifest) || len(pack.Parts) != len(want.Parts) {
			t.Fatalf("pack %d manifest differs", i)
		}
		for j, part := range pack.Parts {
			if part.Path != want.Parts[j].Path || !bytes.Equal(part.Gzip, want.Parts[j].Gzip) {
				t.Fatalf("pack %d part %s differs", i, part.Path)
			}
		}
	}
}

// raidStockMeasured collects, per player name, whether any fight measured the
// preparation part's reported stock (measured.stock = 1), and fails on a stock
// value that is present while the measure says unmeasured.
func raidStockMeasured(t *testing.T, page raidPageModel) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	parts := 0
	for _, group := range [][]raidPlayerView{page.Ranked, page.Provisional, page.Unscored} {
		for _, pl := range group {
			for _, f := range pl.Fights {
				for _, part := range f.Parts {
					if part.Name != "preparation" {
						continue
					}
					parts++
					measured, ok := part.Evidence.Counts["measured.stock"]
					if !ok {
						t.Fatalf("%s: preparation part without a stock measure entry", pl.Name)
					}
					_, value := part.Evidence.Counts["points_tenths.stock"]
					if value != (measured == 1) {
						t.Fatalf("%s: stock value present=%v but measured=%d", pl.Name, value, measured)
					}
					out[pl.Name] = out[pl.Name] || measured == 1
				}
			}
		}
	}
	if parts == 0 {
		t.Fatal("no preparation part on the page")
	}
	return out
}

// Server scoring may have no prep reports for a night. Empty prep bytes (nil or
// zero-length) must leave preparation stock UNMEASURED for every player, never
// scored as missing (0), and must publish the same night as no save at all.
// The control variant shows the check sees a measured stock when a report matches.
func TestRaidPipelineBuildEmptyPrepIsUnmeasured(t *testing.T) {
	t.Parallel() // only reads package state; the tests that swap it are serial and restore it first
	path, _ := syntheticNightFile(t, 6<<20, 60, 0)
	raw := readFile(t, path)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	o := raidPipelineOptions()
	var first []byte
	for _, prep := range [][]byte{nil, {}} {
		nights, err := pipeline.Build(bytes.NewReader(raw), prep, c, o)
		if err != nil || len(nights) != 1 {
			t.Fatalf("prep len %d: %d runs, %v", len(prep), len(nights), err)
		}
		n := nights[0]
		if n.Status != pipeline.StatusPublished || n.PrepMatched != 0 || len(n.Packs) != 2 {
			t.Fatalf("prep len %d: status=%q matched=%d packs=%d", len(prep), n.Status, n.PrepMatched, len(n.Packs))
		}
		if first == nil {
			first = n.File.Bytes
		} else if !bytes.Equal(first, n.File.Bytes) {
			t.Fatal("empty prep bytes and no prep publish different nights")
		}
		pages, err := pipeline.ReadPages(bytes.NewReader(raw), prep, c, o)
		if err != nil || len(pages) != 1 {
			t.Fatalf("prep len %d: pages=%d %v", len(prep), len(pages), err)
		}
		for name, measured := range raidStockMeasured(t, pages[0]) {
			if measured {
				t.Fatalf("prep len %d: %s has a measured stock without any prep report", len(prep), name)
			}
		}
	}
	stamp := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC).Unix()
	save := raidPrepStore([]int64{stamp}, []string{"Synthetic11-Example"})
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), save, c, o)
	if err != nil || len(pages) != 1 {
		t.Fatalf("control: pages=%d %v", len(pages), err)
	}
	measured := raidStockMeasured(t, pages[0])
	if !measured["Synthetic11-Example"] {
		t.Fatal("control: the matched report did not measure stock, so the unmeasured check proves nothing")
	}
	for name, m := range measured {
		if m && name != "Synthetic11-Example" {
			t.Fatalf("control: %s measured stock without a report", name)
		}
	}
	nights, err := pipeline.Build(bytes.NewReader(raw), save, c, o)
	if err != nil || len(nights) != 1 || nights[0].PrepMatched != 1 || bytes.Equal(nights[0].File.Bytes, first) {
		t.Fatalf("control: Build with a matched report: runs=%d err=%v", len(nights), err)
	}
}
