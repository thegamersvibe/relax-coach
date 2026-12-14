package main

import (
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidPrepExcerpt is the bounded prep excerpt (EXTRACTION-CONTRACT v1) for the
// upload in, from save: the scope is the find pass's index read of raw (the
// same bytes the upload sends, bound by its digest), its runs declared by the
// upload's own night ids. Both enqueue paths call it. Any missing save,
// invalid scope, digest mismatch or refused store yields nil: the raw upload
// goes without prep, never with a partial or guessed one.
func (b *nativeBridge) raidPrepExcerpt(in upload.RawInput, raw io.ReadSeeker, save []byte) []byte {
	if len(save) == 0 || len(save) > raidSaveMaxBytes || raw == nil || b.raidRulesErr != nil {
		return nil
	}
	ids, source, err := upload.InputScope(in)
	if err != nil {
		return nil
	}
	if _, err = raw.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	runs, scope, err := pipeline.PrepScope(raw, b.raidRules, raidPipelineOptions(), ids)
	if err != nil || scope.SHA256 != source.SHA256 || scope.Bytes != source.Bytes {
		return nil
	}
	out, _ := prepread.Excerpt(save, runs)
	return out
}

// selectedRaidSave reads RelaxRaid.lua for the account and game selected now,
// for upload-only's excerpt: the same secure account opening and size bound as
// raidSaveLocked, without its officer admission (route authorization is
// unchanged). It never consults another account or a last-good save; a file
// that is missing, oversized or changes while read is no save.
func (a *App) selectedRaidSave() []byte {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rescanAccountsLocked()
	data, err := a.readRaidSaveLocked()
	if err != nil {
		return nil
	}
	return data
}
