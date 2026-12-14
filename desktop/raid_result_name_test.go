package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
)

// The night file and the listing name the run by the last zone name the log
// wrote for its instance id (fights.runName); the configured label only titles
// a run the log names nowhere and never enters the night file.
func TestRaidNightFileNamesRunByLastZoneLine(t *testing.T) {
	c := raidPrepConfig(t)
	const configured = "Configured Label Must Not Leak"
	const instance int64 = 99
	c.Instances.Instances = []cfg.Instance{{ID: instance, Name: configured, Kind: "raid"}}
	const logged = "  Élan-e\u0301 <Training>& Halls  "
	type step struct {
		kind, name string
		instance   int64
		gap        time.Duration
	}
	zone := step{kind: "zone", name: logged, instance: instance}
	rename := step{kind: "zone", name: "Later Logged Label", instance: instance}
	outside := step{kind: "zone", name: "Training Outdoors"}
	boss := step{kind: "boss"}
	header := step{kind: "header"}
	for _, tc := range []struct {
		name  string
		steps []step
		want  []any
	}{
		{"opened", []step{zone, boss}, []any{logged}},
		{"no-opening-line", []step{boss}, []any{nil}},
		{"line-without-name", []step{{kind: "zone", instance: instance}, boss}, []any{nil}},
		{"same-zone-replaces", []step{zone, boss, rename, boss}, []any{"Later Logged Label"}},
		{"same-zone-without-name-keeps", []step{zone, boss, {kind: "zone", instance: instance}, boss}, []any{logged}},
		{"accepted-return-renames", []step{zone, boss, outside, rename, boss}, []any{"Later Logged Label"}},
		{"outside-does-not-rename", []step{zone, boss, outside}, []any{logged}},
		{"return-names-inferred-run", []step{boss, outside, rename, boss}, []any{"Later Logged Label"}},
		{"expired-return-opens-new-run", []step{zone, boss, outside, {kind: "zone", name: "New Opening", instance: instance, gap: time.Hour}, boss}, []any{logged, "New Opening"}},
		{"different-instance", []step{zone, boss, {kind: "zone", name: "Other Training Halls", instance: 99001}, boss}, []any{logged, "Other Training Halls"}},
		{"header-forgets-name", []step{zone, boss, header, boss}, []any{logged, nil}},
		{"empty-visit-before-header", []step{zone, header, boss}, []any{nil}},
		{"header-followed-by-zone", []step{zone, boss, header, rename, boss}, []any{logged, "Later Logged Label"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw bytes.Buffer
			at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
			current := instance
			for _, s := range tc.steps {
				at = at.Add(s.gap)
				switch s.kind {
				case "zone":
					current = s.instance
					fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(current), fixture.Text(s.name), fixture.Number(1))
				case "header":
					current = instance
					fixture.Write(&raw, at, 3, "COMBAT_LOG_VERSION", fixture.Number(22), fixture.Field("ADVANCED_LOG_ENABLED"), fixture.Number(1), fixture.Field("BUILD_VERSION"), fixture.Text("1.2.3.456"), fixture.Field("PROJECT_ID"), fixture.Number(99))
				case "boss":
					fixture.Write(&raw, at, 3, "ENCOUNTER_START", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(current))
					fixture.Write(&raw, at.Add(time.Second), 3, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
					at = at.Add(time.Minute)
					fixture.Write(&raw, at, 3, "ENCOUNTER_END", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
				}
				at = at.Add(time.Minute)
			}
			pages, err := readRaidPages(bytes.NewReader(raw.Bytes()), nil, c)
			if err != nil || len(pages) != len(tc.want) {
				t.Fatalf("runs=%d want=%d err=%v", len(pages), len(tc.want), err)
			}
			again, err := readRaidPages(bytes.NewReader(raw.Bytes()), nil, c)
			if err != nil || len(again) != len(pages) {
				t.Fatalf("second read: %v", err)
			}
			for i, page := range pages {
				if len(page.Parsed.Skipped) != 0 {
					t.Fatalf("fixture lost log lines: %v", page.Parsed.Skipped)
				}
				var v map[string]any
				if err := json.Unmarshal(page.NightFile.Bytes, &v); err != nil {
					t.Fatal(err)
				}
				if name := v["raid"].(map[string]any)["name"]; name != tc.want[i] {
					t.Errorf("run %d name=%#v want=%#v", i, name, tc.want[i])
				}
				if bytes.Contains(page.NightFile.Bytes, []byte(configured)) {
					t.Error("configured display label substituted for logged name")
				}
				if !bytes.Equal(page.NightFile.Bytes, again[i].NightFile.Bytes) {
					t.Error("repeated read changed canonical bytes")
				}
			}
			for i, page := range pages {
				// The listing title is the night file's name; the configured
				// label only when the night file has none.
				want := configured
				if name, ok := tc.want[i].(string); ok {
					want = name
				}
				if page.Title != want {
					t.Errorf("run %d listing title=%q want %q", i, page.Title, want)
				}
			}
		})
	}
}
