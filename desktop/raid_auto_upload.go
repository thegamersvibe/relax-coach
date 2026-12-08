package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Queue only this scoring action's successfully published raid files. Enqueue
// persists a detached snapshot and wakes the existing asynchronous worker; no
// membership lookup, quiet wait, raw-log compression or HTTP work runs on the page path.
// Keep enqueue ordered with scoring so an older action cannot replace a re-score.
func (b *nativeBridge) queueSavedRaidPages(pages []raidPageModel, source *os.File) ([]string, error) {
	m := b.services.uploads
	if m == nil {
		return nil, nil
	}
	if s := m.Status(); !s.Linked || !s.Enabled {
		return nil, nil
	}
	type candidate struct {
		page   raidPageModel
		logger string
		start  int64
	}
	var candidates []candidate
	counts := map[string]int{}
	for _, p := range pages {
		if p.SavedNight == "" || p.NightFile.Name == "" || len(p.NightFile.Bytes) == 0 {
			continue
		}
		var header struct {
			Kind    string
			Loggers []string
			Start   struct{ TimeMs int64 }
		}
		if json.Unmarshal(p.NightFile.Bytes, &header) != nil || header.Kind != "raid" {
			continue
		}
		c := candidate{page: p, start: header.Start.TimeMs}
		if len(header.Loggers) == 1 && header.Loggers[0] != "" {
			c.logger = header.Loggers[0]
			counts[c.logger]++
		}
		candidates = append(candidates, c)
	}
	// The site binds one logger and night list to the whole file's raw hash.
	// Separate inputs for other characters would collide with that same upload.
	logger := ""
	var earliest int64
	for _, c := range candidates {
		if c.logger != "" && (counts[c.logger] > counts[logger] || counts[c.logger] == counts[logger] && c.start < earliest) {
			logger, earliest = c.logger, c.start
		}
	}
	in := upload.RawInput{Path: source.Name()}
	var notices []string
	for _, c := range candidates {
		p := c.page
		if c.logger == "" {
			notices = append(notices, "Night "+p.Date+" not queued: no logger identified")
		} else if c.logger != logger {
			notices = append(notices, "Night "+p.Date+" not queued: logged by a different character than the rest of this log")
		} else {
			in.Nights = append(in.Nights, upload.NightFile{Name: filepath.Base(p.SavedNight), Bytes: p.NightFile.Bytes, Packs: p.BrowsePacks, PackError: p.BrowseError})
		}
	}
	if len(in.Nights) == 0 {
		return notices, nil
	}
	return notices, b.queueRaidUpload(in)
}
