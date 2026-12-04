package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Queue only this scoring action's successfully published raid files. Enqueue
// persists a detached snapshot and wakes the existing asynchronous worker; no
// membership lookup, quiet wait, compression or HTTP work runs on the page path.
// Keep enqueue ordered with scoring so an older action cannot replace a re-score.
func (b *nativeBridge) queueSavedRaidPages(pages []raidPageModel, source *os.File) error {
	m := b.services.uploads
	if m == nil {
		return nil
	}
	if s := m.Status(); !s.Linked || !s.Enabled {
		return nil
	}
	in := upload.RawInput{Path: source.Name()}
	for _, p := range pages {
		if p.SavedNight == "" || p.NightFile.Name == "" || len(p.NightFile.Bytes) == 0 {
			continue
		}
		var header struct{ Kind string }
		if json.Unmarshal(p.NightFile.Bytes, &header) != nil || header.Kind != "raid" {
			continue
		}
		in.Nights = append(in.Nights, upload.NightFile{Name: filepath.Base(p.SavedNight), Bytes: p.NightFile.Bytes})
	}
	if len(in.Nights) == 0 {
		return nil
	}
	return b.queueRaidUpload(in)
}
