package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

func TestRaidPackMemberAndUnknownSkipBuild(t *testing.T) {
	for _, known := range []bool{false, true} {
		t.Run(map[bool]string{false: "unknown", true: "member"}[known], func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, _ := raidAutoLog(t, game)
			m, _, dir := raidAutoUploads(t, b, true, true)
			if known {
				m.Start()
				raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Role == "member" })
			}
			// Any attempted fight capture would fail visibly.
			t.Setenv("TMPDIR", path)
			t.Setenv("TMP", path)
			t.Setenv("TEMP", path)
			html := raidCallHTML(t, b, "raidOpen", path)
			if strings.Contains(html, "Browse pack not built") {
				t.Fatal("pack built before officer admission")
			}
			m.Close()
			files, err := filepath.Glob(filepath.Join(dir, "pack-*.json"))
			if err != nil || len(files) != 0 {
				t.Fatal("member/unknown staged pack", err)
			}
			if m.Status().PackMessage != "" {
				t.Fatal("member pack notice", m.Status())
			}
		})
	}
}

func TestRaidPackRebuildUsesExactCurrentNight(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	if err := os.WriteFile(path, raidPackLog(t), 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	pages, err := readRaidPagesSelected(file, nil, b.raidRules, "", -1, true)
	if err != nil {
		t.Fatal(err)
	}
	in := upload.RawInput{Path: path, Nights: []upload.NightFile{{Name: pages[0].NightFile.Name, Bytes: pages[0].NightFile.Bytes}}}
	build := raidPackBuilder(b.raidRules)
	packs, err := build(context.Background(), in, in.Nights[0])
	if err != nil || !reflect.DeepEqual(packs, pages[0].BrowsePacks) {
		t.Fatal("rebuild differs from exact writer output", err)
	}
	changed := in.Nights[0]
	changed.Bytes = append(append([]byte(nil), changed.Bytes...), ' ')
	if _, err = build(context.Background(), in, changed); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatal("rebuild relabelled a different night", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = build(ctx, in, in.Nights[0]); !errors.Is(err, context.Canceled) {
		t.Fatal("rebuild ignored cancellation", err)
	}
}
