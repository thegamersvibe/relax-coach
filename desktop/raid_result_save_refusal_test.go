package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRaidArtifactRefusalKeepsPage(t *testing.T) {
	for _, mode := range []string{"linked_folder", "linked_file", "file_directory", "edited_stale", "linked_html", "html_directory"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			raw := raidBossBoundaryLog(t, false, true, mode == "edited_stale", 1)
			log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			if err := os.MkdirAll(filepath.Dir(log), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(log, raw, 0600); err != nil {
				t.Fatal(err)
			}
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != 1 {
				t.Fatalf("fixture: %v", err)
			}
			name := pages[0].NightFile.Name
			if mode == "edited_stale" {
				name = pages[0].NoBossNight
			}
			dir := filepath.Join(filepath.Dir(configPath()), "raids")
			outside := t.TempDir()
			if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "linked_folder" {
				if err := os.Symlink(outside, dir); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			} else if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, name)
			htmlPath := strings.TrimSuffix(target, ".json") + ".html"
			protected := target
			data := []byte("synthetic protected content")
			wantSavedNight := false
			switch mode {
			case "linked_file", "linked_html":
				protected = filepath.Join(outside, "protected.txt")
				link := target
				if mode == "linked_html" {
					link, wantSavedNight = htmlPath, true
				}
				if err := os.Symlink(protected, link); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "edited_stale":
				data = append(raidLegacyNightBytes(t, "raid"), '\n')
			case "file_directory", "html_directory":
				folder := target
				if mode == "html_directory" {
					folder, wantSavedNight = htmlPath, true
				}
				if err := os.Mkdir(folder, 0700); err != nil {
					t.Fatal(err)
				}
				protected = filepath.Join(folder, "keep.txt")
			}
			if err := os.WriteFile(protected, data, 0600); err != nil {
				t.Fatal(err)
			}
			savedHTML := htmlPath
			if mode == "linked_folder" || mode == "linked_html" || mode == "html_directory" {
				savedHTML = filepath.Join(filepath.Dir(dir), "raid-pages", filepath.Base(htmlPath))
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
				if !strings.Contains(html, `id="raid-ranked"`) || !strings.Contains(html, "could not save raid results:") || strings.Contains(html, "Night file saved:") != wantSavedNight {
					t.Errorf("%s dropped page or misreported refusal: %s", method, html)
				}
				if mode == "edited_stale" && !strings.Contains(html, "refusing to remove unrecognized night file") {
					t.Error("edited legacy cleanup refusal missing")
				}
				if mode == "linked_folder" {
					if strings.Count(html, "refusing linked raids directory") != 1 {
						t.Error("on-screen report repeats the same save refusal")
					}
				} else if mode != "edited_stale" && !strings.Contains(html, "refusing to save non-regular night file") {
					t.Error("save refusal uses removal wording")
				}
				if after, err := os.ReadFile(protected); err != nil || !bytes.Equal(after, data) {
					t.Errorf("protected artifact changed: %v", err)
				}
				if after, err := os.ReadFile(log); err != nil || !bytes.Equal(after, raw) {
					t.Errorf("source changed: %v", err)
				}
				if page, err := os.ReadFile(savedHTML); err != nil || !bytes.Contains(page, []byte(`id="raid-ranked"`)) || bytes.Contains(page, []byte("could not save")) {
					t.Errorf("%s did not save page without local save errors: %v", method, err)
				} else if err := os.WriteFile(savedHTML, []byte("stale"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "linked_folder" {
				if _, err := os.Stat(htmlPath); !os.IsNotExist(err) {
					t.Errorf("HTML followed linked raids folder: %v", err)
				}
			}
		})
	}
}

func TestRaidFallbackPageProtectsPaths(t *testing.T) {
	for _, mode := range []string{"linked_folder", "linked_file", "selected_log", "selected_hardlink"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			raw := raidPublicationRefusalLog("normal")
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != 1 {
				t.Fatalf("fixture: %v", err)
			}
			root := filepath.Dir(configPath())
			if err := os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "raids"), []byte("blocked"), 0600); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "raid-pages")
			outside := t.TempDir()
			if mode == "linked_folder" {
				if err := os.Symlink(outside, dir); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			} else if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, strings.TrimSuffix(pages[0].NightFile.Name, ".json")+".html")
			protected := target
			if mode == "linked_file" {
				protected = filepath.Join(outside, "protected.html")
				if err := os.Symlink(protected, target); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			if err := os.WriteFile(protected, raw, 0600); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			if err := os.MkdirAll(filepath.Dir(log), 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "selected_log" {
				log = target
			} else if mode == "selected_hardlink" {
				if err := os.Link(target, log); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(log, raw, 0600); err != nil {
				t.Fatal(err)
			}
			html := raidCallHTML(t, b, "raidOpen", log)
			if !strings.Contains(html, `id="raid-ranked"`) || !strings.Contains(html, "officer page not saved:") || strings.Contains(html, "Officer page saved:") || strings.Contains(html, "Night file saved:") {
				t.Fatalf("fallback failure lost page or claimed save: %s", html)
			}
			if data, err := os.ReadFile(protected); err != nil || !bytes.Equal(data, raw) {
				t.Fatalf("unsafe fallback changed protected bytes: %v", err)
			}
		})
	}
}

func TestRaidRefusalDoesNotBlockOtherNights(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
	raidOpeningLog(t, log, 99, 88)
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil || len(pages) != 2 {
		t.Fatalf("fixture: %v", err)
	}
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	blocked := filepath.Join(dir, pages[0].NightFile.Name)
	if err := os.MkdirAll(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"raidOpen", "raidNight"} {
		arg := log
		if method == "raidNight" {
			arg = "1"
		}
		html := raidCallHTML(t, b, method, arg)
		if !strings.Contains(html, `id="raid-ranked"`) {
			t.Error("one refusal dropped all nights")
		}
		for _, page := range pages {
			path := filepath.Join(dir, strings.TrimSuffix(page.NightFile.Name, ".json")+".html")
			if data, err := os.ReadFile(path); err != nil || !bytes.Contains(data, []byte(`id="raid-ranked"`)) {
				t.Errorf("one refusal prevented another page save: %v", err)
			}
		}
		if data, err := os.ReadFile(filepath.Join(dir, pages[1].NightFile.Name)); err != nil || !bytes.Equal(data, pages[1].NightFile.Bytes) {
			t.Errorf("one refusal prevented another night publication: %v", err)
		}
	}
}
