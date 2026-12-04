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

// Save the officer page and, only with a complete boss, its night file in
// the app's own configuration area, never beside/over the selected raw log.
// Each replacement is a complete synced file; the pair is not a transaction.
func saveRaidPages(pages []raidPageModel, source *os.File) error {
	path := configPath()
	if path == "" {
		return errors.New("configuration directory is unavailable")
	}
	dir := filepath.Join(filepath.Dir(path), "raids")
	for i, p := range pages {
		pages[i].SavedNight = ""
		name := p.NightFile.Name
		if name == "" {
			name = p.LocalPageName
		}
		if p.NoBossNight != "" {
			name = p.NoBossNight
		}
		if name == "" {
			continue
		} // unlisted runs remain display-only
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		// Predictions are ephemeral even when the screen includes a comparison.
		p.Comparison = nil
		p.ComparisonError = ""
		p.SavedNight = ""
		body, err := renderRaidBody(p)
		if err != nil {
			return err
		}
		html := `<!doctype html><html lang="en"><meta charset="utf-8"><title>Relax Coach officer page</title><style>body{font-family:system-ui,sans-serif;max-width:100em;margin:2em auto;padding:1em}table{border-collapse:collapse}td,th{padding:.4em;border:1px solid #aaa;text-align:left}.card{margin:1.5em 0}.raid-player-detail[hidden]{display:block}button,input,#raid-comparison,.actions{display:none}</style><body>` + body + `</body></html>`
		nightPath := filepath.Join(dir, name)
		info, err := raidArtifactTarget(dir, nightPath, source)
		if err != nil {
			return err
		}
		htmlPath := strings.TrimSuffix(nightPath, ".json") + ".html"
		if _, err := raidArtifactTarget(dir, htmlPath, source); err != nil {
			return err
		}
		if p.NoBossNight != "" {
			// Remove only the old writer's exact sidecar in the app-owned directory.
			// Never glob by date: complete-boss files have different identities.
			if info != nil {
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
			}
		} else if p.NightFile.Name != "" {
			if err := writeRaidArtifact(nightPath, p.NightFile.Bytes); err != nil {
				return err
			}
		}
		if err := writeRaidArtifact(htmlPath, []byte(html)); err != nil {
			return err
		}
		if p.NightFile.Name != "" {
			pages[i].SavedNight = nightPath
		}
	}
	return nil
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
