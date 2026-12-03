package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// The embedded officer view had no disk copy. Save both projections together in
// the app's own configuration area, never beside/over the selected raw log.
// Each replacement is a complete synced file; the pair is not a transaction.
func saveRaidPages(pages []raidPageModel) error {
	path := configPath()
	if path == "" {
		return errors.New("configuration directory is unavailable")
	}
	dir := filepath.Join(filepath.Dir(path), "raids")
	for i, p := range pages {
		if p.NightFile.Name == "" {
			continue
		} // unknown runs remain display-only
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
		nightPath := filepath.Join(dir, p.NightFile.Name)
		if err := writeRaidArtifact(nightPath, p.NightFile.Bytes); err != nil {
			return err
		}
		if err := writeRaidArtifact(strings.TrimSuffix(nightPath, ".json")+".html", []byte(html)); err != nil {
			return err
		}
		pages[i].SavedNight = nightPath
	}
	return nil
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
