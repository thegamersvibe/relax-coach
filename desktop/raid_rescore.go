package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/wclog"
)

// rescoreGrownLog scores a queued log again that grew after it was scored, for
// the upload worker, which replaces the job. It is raidOpen for that path
// without the page: the same admission, selected account's save, rules and
// saved files, and it returns the notice for each night left out. App.mu is not
// held while the log is read, as for a pack rebuild.
func (b *nativeBridge) rescoreGrownLog(ctx context.Context, old upload.RawInput) (upload.RawInput, []string, error) {
	var none upload.RawInput
	if old.Found != nil {
		in, notices, err := b.uploadOnlyInputWithin(ctx, old.Path)
		if err == nil && in.Found == nil {
			err = raidNothingLeft(notices)
		}
		if err == nil {
			err = raidScoredGrown(ctx, old, in.Found.Source)
		}
		if err != nil {
			return none, nil, err
		}
		return in, notices, nil
	}
	// The site is not asked here: the worker's pass has just done that.
	b.app.mu.Lock()
	b.app.rescanAccountsLocked()
	save, err := b.app.raidSaveLocked()
	b.app.mu.Unlock()
	if err != nil {
		return none, nil, err
	}
	file, err := openRaidLog("", old.Path)
	if err != nil {
		return none, nil, err
	}
	defer file.Close()
	raw := raidPackReader{ctx, file}
	status := b.services.uploads.Status()
	buildPacks := status.IsOfficer && (status.Role == "officer" || status.Role == "admin")
	pages, err := readRaidPagesSelected(raw, save, b.raidRules, "", -1, buildPacks)
	if err != nil {
		return none, nil, err
	}
	if len(pages) == 0 {
		return none, nil, raidNothingLeft(nil)
	}
	source := pages[0].Source // every page's: one read of the whole log
	if err = raidScoredGrown(ctx, old, upload.Digest{SHA256: source.SHA256, Bytes: source.Bytes}); err != nil {
		return none, nil, err
	}
	b.app.mu.Lock()
	if err = ctx.Err(); err == nil { // else a newer score may have saved its files
		err = saveRaidPages(pages, file)
	}
	b.app.mu.Unlock()
	for _, p := range pages {
		if p.NightFile.Name != "" && p.SavedNight == "" && err != nil {
			return none, nil, err // never upload the log without one of its nights
		}
	}
	in, notices := b.savedRaidInput(pages, old.Path, raw, save)
	notices = append(notices, raidRefusedNights(pages)...)
	if len(in.Nights) == 0 {
		return none, nil, raidNothingLeft(notices)
	}
	return in, notices, nil
}

// raidRefusedNights is a notice for each raid night with a boss whose night file
// was refused. The page of a log opened by hand shows the reason itself; nobody
// sees the page of an automatic score.
func raidRefusedNights(pages []raidPageModel) []string {
	var notices []string
	for _, p := range pages {
		if p.RefusedBossNight && p.Kind() == model.RunRaid {
			reason := strings.TrimPrefix(p.NightFileError, "Night file not saved: ")
			notices = append(notices, "Night "+p.Date+" not queued: its night file was refused ("+reason+")")
		}
	}
	return notices
}

// raidNothingLeft says why no night of a log can be uploaded.
func raidNothingLeft(notices []string) error {
	if len(notices) > 0 {
		return errors.New(strings.Join(notices, "; ") + ".")
	}
	return errors.New(raidUploadOnlyNoRaidNight)
}

// raidScoredGrown checks the bytes that were just scored, named by their
// digest: they begin with exactly the bytes old was scored from, and they are
// no rebuilt log. The path may hold another file than at the worker's check, or
// than the one scored; the digest is what ties this read to the score.
func raidScoredGrown(ctx context.Context, old upload.RawInput, scored upload.Digest) error {
	_, was, err := upload.InputScope(old)
	if err != nil {
		return err
	}
	if scored.Bytes < was.Bytes {
		return upload.ErrSourceChanged
	}
	file, err := openRaidLog("", old.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	raw := raidPackReader{ctx, file}
	begin, whole := sha256.New(), sha256.New()
	log := io.TeeReader(io.MultiReader(
		io.TeeReader(io.LimitReader(raw, was.Bytes), begin),
		io.LimitReader(raw, scored.Bytes-was.Bytes)), whole)
	rebuilt, err := wclog.IsRebuilt(log)
	if err == nil {
		_, err = io.Copy(io.Discard, log) // IsRebuilt stops at the mark
	}
	if err != nil {
		return fmt.Errorf("could not check the combat log: %w", err)
	}
	if hex.EncodeToString(begin.Sum(nil)) != was.SHA256 || hex.EncodeToString(whole.Sum(nil)) != scored.SHA256 {
		return upload.ErrSourceChanged
	}
	if rebuilt {
		return errRaidRebuiltUpload
	}
	return nil
}
