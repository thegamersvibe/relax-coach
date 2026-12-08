package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// enchantsNightLog is one boss kill by six synthetic players. Player A wears
// 19 enchanted items, B the same with a bare chest and cloak, and C an empty
// feet slot and nothing else bare; D, E and F log a snapshot with no gear list.
func enchantsNightLog(t *testing.T) ([]byte, []model.Actor) {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 3, 4, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	boss := model.Actor{ID: "Creature-0-1-99-1-42-00000001", Name: "Training Colossus", Flags: 0xa48}
	players := make([]model.Actor, 6)
	for i := range players {
		players[i] = model.Actor{ID: "Player-8888-0000AC0" + string(rune('1'+i)), Name: "Enchantcheck" + string(rune('A'+i)) + "-Example", Flags: 0x514}
	}
	write(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	write(time.Millisecond, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	for i, p := range players {
		info := model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)}
		if i < 3 {
			for slot := 0; slot < 19; slot++ {
				info.Gear = append(info.Gear, model.GearSlot{ItemID: int64(810001 + slot), ItemLevel: 60, Extra: []string{"(1900,0,0)", "()", "()"}})
			}
		}
		switch i {
		case 1:
			info.Gear[4].Extra, info.Gear[14].Extra = []string{"()", "()", "()"}, []string{"(0,2506,0)", "()", "()"}
		case 2:
			info.Gear[7] = model.GearSlot{Extra: []string{"()", "()", "()"}}
		}
		write(time.Second+time.Millisecond, "COMBATANT_INFO", fixture.Combatant(info)...)
	}
	for i, p := range players {
		hit := append(fixture.Actor(p), fixture.Actor(boss)...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{6000, 6000, -1, 1, 0, 0, 0, 0, 0, 0} {
			hit = append(hit, fixture.Number(v))
		}
		write(time.Duration(i+2)*time.Second, "SWING_DAMAGE_LANDED", hit...)
	}
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes(), players
}

// Through the app's own page path with the shipped rules and nothing
// registered by the test: the night file carries the enchant counts in the
// preparation part, and the format-2 gear object marks the same slots.
func TestRaidPageScoresAndMarksMissingEnchants(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	raw, players := enchantsNightLog(t)
	pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	var night struct {
		Players map[string]struct {
			Fights map[string]struct {
				Parts struct {
					Preparation *struct {
						Score    float64 `json:"score"`
						Coverage float64 `json:"coverage"`
						Evidence struct {
							Counts map[string]int64 `json:"counts"`
						} `json:"evidence"`
					} `json:"preparation"`
				} `json:"parts"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(pages[0].NightFile.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		measured                bool
		score                   float64
		checked, missing, tenth int64
	}{{true, 100, 6, 0, 1000}, {true, 50, 6, 2, 500}, {true, 100, 5, 0, 1000}, {}, {}, {}} {
		p, ok := night.Players[players[i].Name]
		if !ok || len(p.Fights) != 1 {
			t.Fatalf("player %d: in file %v, fights %d", i, ok, len(p.Fights))
		}
		for _, f := range p.Fights {
			prep := f.Parts.Preparation
			if !want.measured {
				// No gear list: unmeasured, never a zero score.
				if prep != nil {
					t.Fatalf("player %d: preparation %+v without a gear list", i, *prep)
				}
				continue
			}
			if prep == nil {
				t.Fatalf("player %d: no preparation part", i)
			}
			got := prep.Evidence.Counts
			if prep.Score != want.score || prep.Coverage != 0.25 || got["measured.enchants"] != 1 || got["points_tenths.enchants"] != want.tenth ||
				got["enchant_slots_checked"] != want.checked || got["enchant_slots_missing"] != want.missing {
				t.Fatalf("player %d: score %v coverage %v counts %v", i, prep.Score, prep.Coverage, got)
			}
		}
	}
	if len(pages[0].BrowsePacks) != 2 {
		t.Fatalf("packs=%d error=%q", len(pages[0].BrowsePacks), pages[0].BrowseError)
	}
	var gear struct {
		Players []struct {
			Gear []map[string]any `json:"gear"`
		} `json:"players"`
	}
	found := false
	for _, part := range pages[0].BrowsePacks[1].Parts {
		if !strings.Contains(part.Path, "x/gear/") {
			continue
		}
		z, err := gzip.NewReader(bytes.NewReader(part.Gzip))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(z)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(body, &gear); err != nil {
			t.Fatal(err)
		}
		found = true
	}
	if !found || len(gear.Players) != len(players) {
		t.Fatalf("gear object: found=%v players=%d", found, len(gear.Players))
	}
	marked := map[int][]float64{}
	for i, p := range gear.Players {
		for _, row := range p.Gear {
			if row["enchant"] != nil || row["tempEnchant"] != nil {
				t.Fatalf("the first site reader requires null here: %v", row)
			}
			if row["missingEnchant"] == true {
				marked[i] = append(marked[i], row["equipSlot"].(float64))
			}
		}
	}
	// One of the gear lists has a bare chest (4) and cloak (14); the
	// cloak's oil does not stand in for an enchant. The others have none.
	slots := 0
	for _, m := range marked {
		slots += len(m)
		if len(m) != 2 || m[0] != 4 || m[1] != 14 {
			t.Fatalf("marked slots %v", marked)
		}
	}
	if len(marked) != 1 || slots != 2 {
		t.Fatalf("marked slots %v", marked)
	}
}
