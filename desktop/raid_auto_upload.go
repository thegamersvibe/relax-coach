package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Queue only this scoring action's successfully published raid files. Enqueue
// persists a detached snapshot and wakes the existing asynchronous worker; no
// membership lookup, quiet wait, raw-log compression or HTTP work runs on the page path.
// Keep enqueue ordered with scoring so an older action cannot replace a re-score.
// save is the RelaxRaid.lua snapshot these pages were scored with; the prep
// excerpt comes from it, never from a later read.
func (b *nativeBridge) queueSavedRaidPages(pages []raidPageModel, source *os.File, save []byte) ([]string, error) {
	m := b.services.uploads
	if m == nil {
		return nil, nil
	}
	if s := m.Status(); !s.Linked || !s.Enabled {
		return nil, nil
	}
	in, notices := b.savedRaidInput(pages, source.Name(), source, save)
	if len(in.Nights) == 0 {
		return notices, nil
	}
	return notices, b.queueRaidUpload(in)
}

// savedRaidInput is the upload of the successfully published raid files in
// pages, scored from raw at path, with a notice for each night left out. It has
// no Nights when there is nothing to upload.
func (b *nativeBridge) savedRaidInput(pages []raidPageModel, path string, raw io.ReadSeeker, save []byte) (upload.RawInput, []string) {
	var saved []raidPageModel
	var candidates []raidUploadCandidate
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
		c := raidUploadCandidate{start: header.Start.TimeMs, date: p.Date}
		if len(header.Loggers) == 1 && header.Loggers[0] != "" {
			c.logger = header.Loggers[0]
		}
		saved, candidates = append(saved, p), append(candidates, c)
	}
	// The site binds one logger and night list to the whole file's raw hash.
	// Separate inputs for other characters would collide with that same upload.
	_, keep, notices := raidUploadGroup(candidates)
	in := upload.RawInput{Path: path}
	for _, i := range keep {
		p := saved[i]
		in.Nights = append(in.Nights, upload.NightFile{Name: filepath.Base(p.SavedNight), Bytes: p.NightFile.Bytes, Packs: p.BrowsePacks, PackError: p.BrowseError})
	}
	if len(in.Nights) != 0 {
		in.PrepExcerpt = b.raidPrepExcerpt(in, raw, save)
	}
	return in, notices
}
