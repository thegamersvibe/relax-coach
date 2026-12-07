package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
)

// Synthetic raw-log repro of complete-boss publication refusal. Missing writer
// metadata is not a failure to read, score or display the local run.
func raidPublicationRefusalLog(mode string) []byte {
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	id := int64(42)
	if mode == "encounter" {
		id = 0
	}
	fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Training Instance"), fixture.Number(1))
	fixture.Write(&raw, at, 3, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	fixture.Write(&raw, at.Add(time.Second), 3, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
	duration, outcome := fixture.Number(60000), fixture.Number(1)
	if mode == "duration" {
		duration = fixture.Text("nil")
	}
	if mode == "outcome" {
		outcome = fixture.Text("nil")
	}
	fixture.Write(&raw, at.Add(time.Minute), 3, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), outcome, duration)
	fixture.Write(&raw, at.Add(2*time.Minute), 3, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Training Outdoors"), fixture.Number(1))
	return raw.Bytes()
}

func TestRaidPublicationRefusalKeepsPage(t *testing.T) {
	for _, mode := range []string{"encounter", "duration", "outcome"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			raw := raidPublicationRefusalLog(mode)
			log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			if err := os.MkdirAll(filepath.Dir(log), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(log, raw, 0600); err != nil {
				t.Fatal(err)
			}
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != 1 {
				t.Errorf("publication refusal discarded readable page: pages=%d err=%v", len(pages), err)
			} else if len(pages[0].Parsed.Skipped) != 0 || pages[0].Bosses != 1 || pages[0].NightFile.Bytes != nil {
				t.Errorf("fixture must reach one complete boss, without upload bytes: %+v", pages[0])
			}
			for _, method := range []string{"raidOpen", "raidPage", "raidNight", "raidOpen"} {
				var html string
				switch method {
				case "raidOpen":
					html = raidCallHTML(t, b, method, log)
				case "raidNight":
					html = raidCallHTML(t, b, method, "0")
				default:
					html = raidCallHTML(t, b, method)
				}
				const refusal = "complete boss missing encounterId, durationMs or outcome"
				if !strings.Contains(html, `id="raid-ranked"`) || !strings.Contains(html, refusal) || strings.Contains(html, "Night file saved:") || strings.Contains(html, "no completed boss fight: not uploaded") {
					t.Errorf("%s lost page or misreported refusal: %s", method, html)
				}
				dir := filepath.Join(filepath.Dir(configPath()), "raids")
				files, err := filepath.Glob(filepath.Join(dir, "*.html"))
				if err != nil || len(files) != 1 {
					t.Errorf("%s local page not saved: %v %v", method, files, err)
				} else {
					data, err := os.ReadFile(files[0])
					if err != nil || !bytes.Contains(data, []byte(`id="raid-ranked"`)) || !bytes.Contains(data, []byte(refusal)) {
						t.Errorf("%s local page/notice lost: %v", method, err)
					}
					if err := os.WriteFile(files[0], []byte("stale"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if files, err := filepath.Glob(filepath.Join(dir, "*.json")); err != nil || len(files) != 0 {
					t.Errorf("invalid night published: %v %v", files, err)
				}
			}
			if after, err := os.ReadFile(log); err != nil || !bytes.Equal(after, raw) {
				t.Fatalf("source changed: %v", err)
			}
		})
	}
}
