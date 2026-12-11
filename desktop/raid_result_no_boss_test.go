package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func raidBossBoundaryLog(t *testing.T, trash, boss, partial bool, success int64) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Training Instance"), fixture.Number(1))
	if trash {
		player := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x511}
		enemy := model.Actor{ID: "Creature-0-1-99-1-900001-000001", Name: "Training Guard", Flags: 0xa48}
		fields := append(fixture.Actor(player), fixture.Actor(enemy)...)
		for _, n := range []int64{87, 99, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(n))
		}
		fixture.Write(&raw, at, 3, "SWING_DAMAGE_LANDED", fields...)
		at = at.Add(time.Minute)
	}
	if boss {
		fixture.Write(&raw, at, 3, "ENCOUNTER_START", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(99))
		fixture.Write(&raw, at.Add(time.Second), 3, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
		at = at.Add(time.Minute)
		if !partial {
			fixture.Write(&raw, at, 3, "ENCOUNTER_END", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(success), fixture.Number(60000))
		}
	}
	fixture.Write(&raw, at.Add(time.Minute), 3, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Training Outdoors"), fixture.Number(1))
	return raw.Bytes()
}

// raidListedTrashLog is a trash-only visit to Training Instance (99) by a
// group of members players, all in one pull. A listed raid needs a group above
// raid_group_size_above (5) to read as listed: a smaller group's run reads as
// the unlisted map would, with no listed-raid notice.
func raidListedTrashLog(t *testing.T, members int) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Training Instance"), fixture.Number(1))
	enemy := model.Actor{ID: "Creature-0-1-99-1-900001-000001", Name: "Training Guard", Flags: 0xa48}
	for i := 0; i < members; i++ {
		player := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x511}
		if i > 0 {
			player = model.Actor{ID: fmt.Sprintf("Player-999-FA0020%02d", i), Name: fmt.Sprintf("Member%d-PvP-EU", i), Flags: 0x514}
		}
		fields := append(fixture.Actor(player), fixture.Actor(enemy)...)
		for _, n := range []int64{87, 99, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(n))
		}
		fixture.Write(&raw, at.Add(time.Duration(i)*time.Second), 3, "SWING_DAMAGE_LANDED", fields...)
	}
	fixture.Write(&raw, at.Add(2*time.Minute), 3, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Training Outdoors"), fixture.Number(1))
	return raw.Bytes()
}

func TestRaidNoBossLegacyFilename(t *testing.T) {
	first := time.Date(2026, 12, 9, 0, 30, 0, 0, time.UTC).UnixMilli()
	run := fights.Run{Kind: model.RunRaid, StartMs: first - 86400000, Fights: []model.Fight{{StartMs: first + 86400000}, {StartMs: first}}}
	if got := raidNoBossNightName(run); got != "night-20261209-e3b0c442.json" {
		t.Fatalf("legacy name must use earliest fight's wall date: %s", got)
	}
	run.Kind = model.RunDungeon
	if got := raidNoBossNightName(run); got != "dungeon-20261209-e3b0c442.json" {
		t.Fatalf("wrong dungeon namespace: %s", got)
	}
	run.Fights = nil
	if got := raidNoBossNightName(run); got != "" {
		t.Fatalf("empty visit has no page filename: %s", got)
	}
}

func TestRaidNoBossDoesNotHideWriterErrors(t *testing.T) {
	run := raidPageFixture()
	run.Fights[0].Partial = true
	run.Source = model.Source{SHA256: "invalid", Bytes: 10}
	accountConfigEnv(t)
	page, err := buildRaidPage(run, logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatalf("writer refusal discarded page: %v", err)
	}
	html, err := renderRaidBody(page)
	if err != nil || !strings.Contains(html, "sourceLog.sha256") || !strings.Contains(html, `id="raid-ranked"`) || page.NightFile.Bytes != nil {
		t.Fatalf("no-boss handling hid writer refusal: %v; %s", err, html)
	}
	if err := saveRaidPages([]raidPageModel{page}, nil); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(configPath()), "raids", "*.html"))
	if err != nil || len(files) != 1 {
		t.Fatalf("writer refusal did not save local page: %v %v", files, err)
	}
}

func TestRaidNoBossUnknownRunLocalPage(t *testing.T) {
	for _, listed := range []bool{false, true} {
		t.Run(fmt.Sprint(listed), func(t *testing.T) {
			accountConfigEnv(t)
			run := raidPageFixture()
			run.Kind = model.RunUnknown
			run.Fights[0].Partial = true
			c := raidPrepConfig(t)
			c.Instances.Instances = nil
			if listed {
				c.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
			}
			page, err := buildRaidPage(run, logfmt.ParseReport{}, nil, c)
			if err != nil || page.NightFile.Name != "" || page.NightFile.Bytes != nil || page.NonRaidLabel != "Unlisted instance run" {
				t.Fatalf("unknown run gained a file or admission: %v", err)
			}
			if (page.NoBossNight != "") != listed {
				t.Fatalf("listed=%v no-boss page=%q", listed, page.NoBossNight)
			}
			if err := saveRaidPages([]raidPageModel{page}, nil); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			if listed {
				html, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(page.NoBossNight, ".json")+".html"))
				if err != nil || !bytes.Contains(html, []byte("no completed boss fight: not uploaded")) {
					t.Fatalf("missing local page: %v", err)
				}
				if _, err := os.Stat(filepath.Join(dir, page.NoBossNight)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("no-boss JSON: %v", err)
				}
			} else if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unlisted run touched results directory: %v", err)
			}
		})
	}
}

func TestRaidNoBossNightStaysLocal(t *testing.T) {
	const notice = "no completed boss fight: not uploaded"
	for _, tc := range []struct {
		name                 string
		trash, boss, partial bool
		success              int64
		wantFile             bool
	}{
		{"trash_only", true, false, false, 0, false},
		{"partial_boss_only", false, true, true, 0, false},
		{"trash_and_partial_boss", true, true, true, 0, false},
		{"kill_only", false, true, false, 1, true},
		{"wipe_only", false, true, false, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, _, bridge := raidOpeningFixture(t)
			kind, prefix, otherPrefix, pageMarker := "raid", "night", "dungeon", "Scoring "
			if !tc.boss {
				// Use a listed dungeon to retain the dungeon trash-only case.
				// Listed-raid trash has its own local-page/admission regression.
				kind, prefix, otherPrefix, pageMarker = "dungeon", "dungeon", "night", "Dungeon run"
			}
			bridge.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: kind}}
			raw := raidBossBoundaryLog(t, tc.trash, tc.boss, tc.partial, tc.success)
			path := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			pages, err := readRaidPages(bytes.NewReader(raw), nil, bridge.raidRules)
			if err != nil || len(pages) != 1 {
				t.Fatalf("night must remain local: pages=%d err=%v", len(pages), err)
			}
			if len(pages[0].Parsed.Skipped) != 0 {
				t.Fatalf("fixture skipped lines: %v", pages[0].Parsed.Skipped)
			}
			if !tc.wantFile && (pages[0].NightFile.Name != "" || pages[0].NightFile.Bytes != nil) {
				t.Fatal("no-boss night has an uploadable file")
			}
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			name := prefix + "-20261209-e3b0c442.json" // exact pre-rule app filename
			if tc.wantFile {
				name = pages[0].NightFile.Name
			}
			jsonPath := filepath.Join(dir, name)
			htmlPath := strings.TrimSuffix(jsonPath, ".json") + ".html"
			neighbors := []string{prefix + "-20261208-e3b0c442.json", prefix + "-20261209-12345678.json", otherPrefix + "-20261209-e3b0c442.json", "notes.json"}
			for _, neighbor := range neighbors {
				if err := os.WriteFile(filepath.Join(dir, neighbor), []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, method := range []string{"raidOpen", "raidPage", "raidNight"} {
				// Stage precisely the sidecar the app used to write, plus its page.
				for _, target := range []string{jsonPath, htmlPath} {
					data := []byte("stale app output")
					if target == jsonPath && !tc.wantFile {
						data = raidLegacyNightBytes(t, kind)
					}
					if err := writeRaidArtifact(target, data); err != nil {
						t.Fatal(err)
					}
				}
				var html string
				switch method {
				case "raidOpen":
					html = raidCallHTML(t, bridge, method, path)
				case "raidNight":
					html = raidCallHTML(t, bridge, method, "0")
				default:
					html = raidCallHTML(t, bridge, method)
				}
				if !strings.Contains(html, `id="raid-ranked"`) || strings.Contains(html, "could not save raid results") {
					t.Fatalf("%s lost the local night: %s", method, html)
				}
				data, err := os.ReadFile(jsonPath)
				if tc.wantFile {
					if err != nil || !bytes.Equal(data, pages[0].NightFile.Bytes) || !strings.Contains(html, "Night file saved:") || strings.Contains(html, notice) {
						t.Fatalf("%s complete boss JSON not saved: %v", method, err)
					}
					var v struct{ Fights []struct{ Outcome string } }
					if err := json.Unmarshal(data, &v); err != nil || len(v.Fights) != 1 {
						t.Fatalf("complete boss JSON: %v", err)
					}
					if tc.success == 0 && v.Fights[0].Outcome != "wipe" {
						t.Fatal("wipe-only night lost its wipe")
					}
				} else if !errors.Is(err, os.ErrNotExist) || !strings.Contains(html, notice) || strings.Contains(html, "Night file saved:") {
					t.Fatalf("%s no-boss sidecar/notice: file err=%v; page=%s", method, err, html)
				}
				officer, err := os.ReadFile(htmlPath)
				if err != nil || !bytes.Contains(officer, []byte("<!doctype html>")) || !bytes.Contains(officer, []byte(pageMarker)) {
					t.Fatalf("%s officer page not replaced: %v", method, err)
				}
				if kind == "dungeon" && (bytes.Contains(officer, []byte("Scoring ")) || bytes.Contains(officer, []byte("first raid"))) {
					t.Fatal("dungeon officer page gained raid history")
				}
				if !tc.wantFile && !bytes.Contains(officer, []byte(notice)) {
					t.Fatal("saved officer page omitted the no-boss notice")
				}
				for _, neighbor := range neighbors {
					if data, err := os.ReadFile(filepath.Join(dir, neighbor)); err != nil || string(data) != "unrelated" {
						t.Fatalf("changed unrelated file %s: %v", neighbor, err)
					}
				}
			}
			// A subsequent save with no stale file must also succeed.
			if html := raidCallHTML(t, bridge, "raidPage"); strings.Contains(html, "could not save raid results") {
				t.Fatal(html)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
				t.Fatal("source log changed")
			}
		})
	}
}
