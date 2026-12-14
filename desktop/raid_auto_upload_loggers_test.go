package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestRaidAutoUploadTieUsesStartNotPageOrder(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, first := raidAutoLog(t, game)
	second := bytes.ReplaceAll(first, []byte("12/9/2026"), []byte("12/10/2026"))
	second = bytes.ReplaceAll(second, []byte("Alia-PvP-EU"), []byte("Balia-PvP-EU"))
	second = bytes.ReplaceAll(second, []byte("Player-999-FA001ABC"), []byte("Player-999-FA002ABC"))
	raw := append(append([]byte{}, first...), second...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil || len(pages) != 2 {
		t.Fatal("fixture needs two nights", err)
	}
	source, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := saveRaidPages(pages, source); err != nil {
		t.Fatal(err)
	}
	m, _, stateDir := raidAutoUploads(t, b, true, true)
	notices, err := b.queueSavedRaidPages([]raidPageModel{pages[1], pages[0]}, source, nil)
	wantNotice := "Night " + pages[1].Date + " not queued: logged by a different character than the rest of this log"
	if err != nil || !reflect.DeepEqual(notices, []string{wantNotice}) || m.Status().Pending != 1 {
		t.Fatal("tie must use the earliest night, not page order", notices, err)
	}
	_, in := raidAutoQueued(t, stateDir)
	if len(in.Nights) != 1 || in.Nights[0].Name != pages[0].NightFile.Name || !bytes.Equal(in.Nights[0].Bytes, pages[0].NightFile.Bytes) {
		t.Fatal("tie queued the later night")
	}
}

func TestRaidAutoUploadSelectsLoggerGroup(t *testing.T) {
	for _, tc := range []struct {
		name    string
		loggers []string
		want    string
	}{
		{"largest", []string{"Balia-PvP-EU", "Alia-PvP-EU", "Alia-PvP-EU", "Cora-PvP-EU"}, "Alia-PvP-EU"},
		{"no_logger", []string{"Alia-PvP-EU", ""}, "Alia-PvP-EU"},
		{"tie_earliest", []string{"Balia-PvP-EU", "Alia-PvP-EU"}, "Balia-PvP-EU"},
		{"none_identified", []string{""}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, first := raidAutoLog(t, game)
			loggerlessPath := filepath.Join(t.TempDir(), "loggerless.txt")
			raidOpeningLog(t, loggerlessPath, 99)
			loggerless, err := os.ReadFile(loggerlessPath)
			if err != nil {
				t.Fatal(err)
			}
			var raw []byte
			for i, logger := range tc.loggers {
				night := loggerless
				if logger != "" {
					night = bytes.ReplaceAll(first, []byte("Alia-PvP-EU"), []byte(logger))
					night = bytes.ReplaceAll(night, []byte("Player-999-FA001ABC"), []byte(fmt.Sprintf("Player-999-FA%03dABC", i+1)))
				}
				night = bytes.ReplaceAll(night, []byte("12/9/2026"), []byte(fmt.Sprintf("12/%d/2026", 9+i)))
				raw = append(raw, night...)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			raidAutoQuiet(t, path)
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != len(tc.loggers) {
				t.Fatalf("fixture nights: got %d, want %d: %v", len(pages), len(tc.loggers), err)
			}
			var wantIDs []string
			var wantFiles []string
			var notices []string
			for i, p := range pages {
				var meta struct {
					NightID string
					Loggers []string
				}
				if json.Unmarshal(p.NightFile.Bytes, &meta) != nil || p.NightFile.Name == "" || p.NightFileError != "" {
					t.Fatal("fixture must publish every night")
				}
				logger := tc.loggers[i]
				if logger == "" {
					if len(meta.Loggers) != 0 {
						t.Fatalf("fixture unexpectedly identified a logger: %v", meta.Loggers)
					}
					notices = append(notices, "Night "+p.Date+" not queued: no logger identified")
				} else {
					if !reflect.DeepEqual(meta.Loggers, []string{logger}) {
						t.Fatalf("fixture logger: %v, want %q", meta.Loggers, logger)
					}
					if logger == tc.want {
						wantIDs = append(wantIDs, meta.NightID)
						wantFiles = append(wantFiles, p.NightFile.Name)
					} else {
						notices = append(notices, "Night "+p.Date+" not queued: logged by a different character than the rest of this log")
					}
				}
			}
			m, f, stateDir := raidAutoUploads(t, b, true, true)
			for _, action := range [][2]string{{"raidOpen", path}, {"raidNight", fmt.Sprint(len(pages) - 1)}, {"raidNight", "0"}} {
				html := raidCallHTML(t, b, action[0], action[1])
				for _, notice := range notices {
					if strings.Count(html, notice) != 1 {
						t.Errorf("%s missing or repeated skip notice %q", action[0], notice)
					}
				}
				if strings.Contains(html, "Guild upload not queued:") || strings.Contains(html, "different combat logs") {
					t.Error("one skipped night incorrectly refused the whole log")
				}
				if !strings.Contains(html, "Night file saved:") || !strings.Contains(html, `id="raid-ranked"`) {
					t.Error("skipped night lost its local page/file")
				}
				wantPending := 0
				if tc.want != "" {
					wantPending = 1
				}
				if m.Status().Pending != wantPending {
					t.Fatalf("queued sources = %d, want %d", m.Status().Pending, wantPending)
				}
			}
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			for _, p := range pages {
				if saved, err := os.ReadFile(filepath.Join(dir, p.NightFile.Name)); err != nil || !bytes.Equal(saved, p.NightFile.Bytes) {
					t.Fatal("local night lost or changed", err)
				}
				if _, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(p.NightFile.Name, ".json")+".html")); err != nil {
					t.Fatal("local officer page lost", err)
				}
			}
			if tc.want == "" {
				f.mu.Lock()
				defer f.mu.Unlock()
				if len(f.calls) != 0 {
					t.Fatal("loggerless nights made site calls")
				}
				return
			}
			_, in := raidAutoQueued(t, stateDir)
			if in.Path != path || len(in.Nights) != len(wantFiles) {
				t.Fatal("one raw input must contain exactly the chosen logger's nights")
			}
			for i, night := range in.Nights {
				if night.Name != wantFiles[i] {
					t.Fatalf("queued %q, want %q", night.Name, wantFiles[i])
				}
				saved, err := os.ReadFile(filepath.Join(dir, night.Name))
				if err != nil || !bytes.Equal(saved, night.Bytes) {
					t.Fatal("queue changed the original written bytes", err)
				}
			}
			m.Start()
			raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
			f.mu.Lock()
			defer f.mu.Unlock()
			manifest := f.manifests[raidUploadHash(raw)]
			sort.Strings(wantIDs)
			if manifest.Logger != tc.want || !reflect.DeepEqual(manifest.NightIDs, wantIDs) || len(f.manifests) != 1 || len(f.nights) != len(wantIDs) || !f.complete[raidUploadHash(raw)] || !bytes.Equal(f.raw[raidUploadHash(raw)], raw) {
				t.Fatal("upload did not preserve the selected group and entire original log", manifest.Logger, manifest.NightIDs)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
				t.Fatal("source log changed", err)
			}
		})
	}
}

func TestRaidAutoUploadNightWithTwoLoggersIsNotQueued(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, first := raidAutoLog(t, game)
	second := bytes.ReplaceAll(first, []byte("12/9/2026"), []byte("12/10/2026"))
	raw := append(append([]byte{}, first...), second...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil || len(pages) != 2 {
		t.Fatal("fixture needs two nights", err)
	}
	source, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := saveRaidPages(pages, source); err != nil {
		t.Fatal(err)
	}
	// The later night names two loggers: it has no single identified logger, so it is skipped
	// even though its first logger matches the earlier night's.
	var night map[string]any
	if err := json.Unmarshal(pages[1].NightFile.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	key := ""
	for k := range night {
		if strings.EqualFold(k, "loggers") {
			key = k
		}
	}
	loggers, _ := night[key].([]any)
	if key == "" || len(loggers) != 1 {
		t.Fatal("fixture night needs exactly one logger", night[key])
	}
	night[key] = []any{loggers[0], "Other-PvP-EU"}
	if pages[1].NightFile.Bytes, err = json.Marshal(night); err != nil {
		t.Fatal(err)
	}
	m, _, stateDir := raidAutoUploads(t, b, true, true)
	notices, err := b.queueSavedRaidPages(pages, source, nil)
	want := []string{"Night " + pages[1].Date + " not queued: no logger identified"}
	if err != nil || !reflect.DeepEqual(notices, want) || m.Status().Pending != 1 {
		t.Fatal("a night listing two loggers must be skipped as unidentified", notices, err)
	}
	_, in := raidAutoQueued(t, stateDir)
	if len(in.Nights) != 1 || in.Nights[0].Name != pages[0].NightFile.Name {
		t.Fatal("only the single-logger night may be queued", len(in.Nights))
	}
}
