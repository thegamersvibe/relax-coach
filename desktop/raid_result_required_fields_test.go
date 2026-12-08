package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Invented raw lines exercise decode -> segmentation -> scoring -> writer.
func TestRaidNightFileEmptyNamesFromRawLog(t *testing.T) {
	c := raidPrepConfig(t)
	c.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Sample Hall", Kind: "raid"}}
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	fixture.Write(&raw, at, -4, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Sample Hall"), fixture.Number(1))
	player := model.Actor{ID: "Player-999-FA001ABC", Name: "Sample One", Flags: 0x511}
	enemy := model.Actor{ID: "Creature-0-1-99-1-900001-000001", Flags: 0xa48}
	fields := append(fixture.Actor(player), fixture.Actor(enemy)...)
	for _, n := range []int64{87, 99, -1, 1, 0, 0, 0, 0, 0, 0} {
		fields = append(fields, fixture.Number(n))
	}
	fixture.Write(&raw, at, -4, "SWING_DAMAGE_LANDED", fields...)
	at = at.Add(time.Minute)
	fixture.Write(&raw, at, -4, "ENCOUNTER_START", fixture.Number(42), fixture.Text(""), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	fixture.Write(&raw, at.Add(time.Second), -4, "SWING_DAMAGE_LANDED", fields...)
	at = at.Add(time.Minute)
	fixture.Write(&raw, at, -4, "ENCOUNTER_END", fixture.Number(42), fixture.Text(""), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	fixture.Write(&raw, at.Add(time.Minute), -4, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Sample Outdoors"), fixture.Number(1))
	pages, err := readRaidPages(bytes.NewReader(raw.Bytes()), nil, c)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	p := pages[0]
	if len(p.Parsed.Skipped) != 0 {
		t.Fatal(p.Parsed.Skipped)
	}
	var v struct {
		Fights []struct {
			Name string
			Type string
		}
	}
	if err := json.Unmarshal(p.NightFile.Bytes, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Fights) != 2 {
		t.Fatalf("fights=%v", v.Fights)
	}
	for _, f := range v.Fights {
		want := "Unnamed fight"
		if f.Type == "boss" {
			want = "Encounter 42"
		}
		if f.Name != want {
			t.Errorf("%s name=%q, want %q", f.Type, f.Name, want)
		}
	}
	// Optional output for an independent, read-only site-validator integration.
	if dir := os.Getenv("RAID_RESULT_TEST_OUT"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "empty-names.json"), p.NightFile.Bytes, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
