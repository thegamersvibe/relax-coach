package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Save the local pages independently of optional night publication/cleanup.
// Each replacement is a complete synced file; the pair is not a transaction.
func saveRaidPages(pages []raidPageModel, source *os.File) error {
	path := configPath()
	if path == "" {
		return errors.New("configuration directory is unavailable")
	}
	dir := filepath.Join(filepath.Dir(path), "raids")
	var failures []error
	for i := range pages {
		p := &pages[i]
		p.SavedNight, p.SavedPage, p.SaveError = "", "", ""
		name := p.NightFile.Name
		if name == "" {
			name = p.LocalPageName
		}
		if p.NoBossNight != "" {
			name = p.NoBossNight
		}
		if name == "" {
			continue // unlisted runs remain display-only
		}
		seenErrors := make(map[string]bool)
		note := func(err error) {
			if seenErrors[err.Error()] {
				return
			}
			seenErrors[err.Error()] = true
			failures = append(failures, err)
			if p.SaveError == "" {
				p.SaveError = "could not save raid results: " + err.Error()
			} else {
				p.SaveError += "; " + err.Error()
			}
		}
		if err := saveRaidNight(*p, dir, name, source); err != nil {
			note(err)
		} else if p.NightFile.Name != "" {
			p.SavedNight = filepath.Join(dir, name)
		}
		pageName := strings.TrimSuffix(name, ".json") + ".html"
		if err := saveRaidOfficerPage(*p, dir, pageName, source); err != nil {
			note(err)
			// Do not follow an unsafe raids folder or HTML target just to keep
			// viewing available. Save only the HTML in a separate checked folder.
			fallback := filepath.Join(filepath.Dir(dir), "raid-pages")
			if err := saveRaidOfficerPage(*p, fallback, pageName, source); err != nil {
				note(fmt.Errorf("officer page not saved: %w", err))
			} else {
				p.SavedPage = filepath.Join(fallback, pageName)
			}
		}
	}
	return errors.Join(failures...)
}

func saveRaidNight(p raidPageModel, dir, name string, source *os.File) error {
	if p.NoBossNight == "" && p.NightFile.Name == "" {
		return nil // publication was refused; no cleanup is authorized
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	nightPath := filepath.Join(dir, name)
	info, err := raidArtifactTarget(dir, nightPath, source)
	if err != nil {
		return err
	}
	if p.NoBossNight == "" {
		return writeRaidArtifact(nightPath, p.NightFile.Bytes)
	}
	// Remove only the old writer's exact sidecar in the app-owned directory.
	// Never glob by date: complete-boss files have different identities.
	if info == nil {
		return nil
	}
	if !raidOwnedNoBossFile(nightPath) {
		return errors.New("refusing to remove unrecognized night file")
	}
	current, err := raidArtifactTarget(dir, nightPath, source)
	if err != nil {
		return err
	}
	if current == nil || !os.SameFile(info, current) {
		return errors.New("night file changed before cleanup")
	}
	if err := os.Remove(nightPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func saveRaidOfficerPage(p raidPageModel, dir, name string, source *os.File) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if _, err := raidArtifactTarget(dir, path, source); err != nil {
		return err
	}
	// Predictions and local save locations do not belong in the standalone page.
	p.Comparison = nil
	p.ComparisonError = ""
	p.SavedNight, p.SavedPage, p.SaveError = "", "", ""
	body, err := renderRaidBody(p)
	if err != nil {
		return err
	}
	html := `<!doctype html><html lang="en"><meta charset="utf-8"><title>Relax Coach officer page</title><style>body{font-family:system-ui,sans-serif;max-width:100em;margin:2em auto;padding:1em}table{border-collapse:collapse}td,th{padding:.4em;border:1px solid #aaa;text-align:left}.card{margin:1.5em 0}.raid-player-detail[hidden]{display:block}button,input,#raid-comparison,.actions{display:none}</style><body>` + body + `</body></html>`
	return writeRaidArtifact(path, []byte(html))
}

// raidNoBossNightName retains the pre-rule page name without creating a night
// identity or uploadable File. Its matching JSON may exist from an older app.
func raidNoBossNightName(run fights.Run) string {
	if len(run.Fights) == 0 {
		return ""
	}
	start := run.Fights[0].StartMs
	for _, f := range run.Fights[1:] {
		if f.StartMs < start {
			start = f.StartMs
		}
	}
	prefix := "night"
	if run.Kind == model.RunDungeon {
		prefix = "dungeon"
	}
	empty := sha256.Sum256(nil)
	return fmt.Sprintf("%s-%s-%x.json", prefix, time.UnixMilli(start).UTC().Format("20060102"), empty[:4])
}

func writeRaidArtifact(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".raid-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	// As with settings, replacement atomicity is platform-dependent; failures
	// reach the UI rather than reporting an unsaved score as saved.
	return os.Rename(temp, path)
}
