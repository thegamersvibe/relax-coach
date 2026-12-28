package main

import (
	"context"
	"errors"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// rescoreGrownLog scores a queued log again that grew after it was scored, for
// the upload worker, which replaces the job. It is raidOpen for that path
// without the page: the same admission, selected account's save, rules and
// saved files. App.mu is not held while the log is read, as for a pack rebuild.
func (b *nativeBridge) rescoreGrownLog(ctx context.Context, old upload.RawInput) (upload.RawInput, error) {
	var none upload.RawInput
	if err := raidUploadable(old.Path); err != nil {
		return none, err
	}
	if old.Found != nil {
		in, _, err := b.uploadOnlyInputWithin(ctx, old.Path)
		if err == nil && in.Found == nil {
			err = errors.New(raidUploadOnlyNoRaidNight)
		}
		return in, err
	}
	// The site is not asked here: the worker's pass has just done that.
	b.app.mu.Lock()
	b.app.rescanAccountsLocked()
	save, err := b.app.raidSaveLocked()
	b.app.mu.Unlock()
	if err != nil {
		return none, err
	}
	file, err := openRaidLog("", old.Path)
	if err != nil {
		return none, err
	}
	defer file.Close()
	raw := raidPackReader{ctx, file}
	status := b.services.uploads.Status()
	buildPacks := status.IsOfficer && (status.Role == "officer" || status.Role == "admin")
	pages, err := readRaidPagesSelected(raw, save, b.raidRules, "", -1, buildPacks)
	if err != nil {
		return none, err
	}
	b.app.mu.Lock()
	if err = ctx.Err(); err == nil { // else a newer score may have saved its files
		err = saveRaidPages(pages, file)
	}
	b.app.mu.Unlock()
	for _, p := range pages {
		if p.NightFile.Name != "" && p.SavedNight == "" && err != nil {
			return none, err // never upload the log without one of its nights
		}
	}
	in, _ := b.savedRaidInput(pages, old.Path, raw, save)
	if len(in.Nights) == 0 {
		return none, errors.New(raidUploadOnlyNoRaidNight)
	}
	return in, nil
}
