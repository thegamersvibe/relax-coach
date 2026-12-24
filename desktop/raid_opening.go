package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Only the chosen combat-log location and night index survive a request, in
// memory. An officer path, its bytes and its parsed prediction never live here.
type raidSelection struct {
	Game, Account, Path string
	Night               int
}

var errRaidPickerStale = errors.New("raid selection changed while choosing a file")

type raidNightChoice struct {
	Index int
	Label string
}
type raidScreen struct {
	Page           *raidPageModel
	Nights         []raidNightChoice
	Selected       int
	LogPath, Error string
	ConfigError    bool
	// Rebuilt: the open log came from a Warcraft Logs report (raidRebuiltNote).
	Rebuilt string
	// ReportClientID is the user's saved Warcraft Logs client ID.
	ReportClientID string
	// Found: what discovery sees while no night is open (raidLogFound).
	Found string
	// AddonWarning: the installed Relax Raid is older than this app ships (raidAddonWarning).
	AddonWarning string
}

func (b *nativeBridge) raidAction(method, arg string) (any, error) {
	return b.raidActionFrom(method, arg, nil)
}

// raidOpenRemoved is raidOpen for Score on this PC: the opened file must
// still be the removed job's log (size, modification time, digest), only its
// checked bytes are scored, and it is checked again before anything is saved
// or queued, so a log that grew or changed in between is refused.
func (b *nativeBridge) raidOpenRemoved(src upload.RemovedLogSource) (any, error) {
	return b.raidActionFrom("raidOpen", src.Path, &src)
}

// raidRemovedScored runs after a removed log was scored and before its second
// check; tests use it to change the file while it is read.
var raidRemovedScored = func(string) {}

// raidRemovedChecked runs after the opened removed log passed its first check
// and before it is scored; tests use it to change the file in between.
var raidRemovedChecked = func(string) {}

func (b *nativeBridge) raidActionFrom(method, arg string, src *upload.RemovedLogSource) (any, error) {
	b.app.mu.Lock()
	defer b.app.mu.Unlock()
	b.app.rescanAccountsLocked()
	// App.mu may be released while the site is asked: an account or
	// selection change in that gap makes this request stale, refused before
	// anything is cleared or scored.
	revision, game, account, selection := b.app.raidRevision, b.app.game, b.app.account, b.app.raidSelection
	save, relocked, err := b.raidAdmitLocked()
	if relocked && (revision != b.app.raidRevision || game != b.app.game || account != b.app.account || selection != b.app.raidSelection) {
		return nil, errRaidPickerStale
	}
	if err != nil {
		b.app.raidSelection = nil
		b.app.raidRevision++
		return nil, err
	}
	return b.raidActionLockedFrom(method, arg, save, src)
}

// Caller holds the selected-account lock through file reading and rendering.
func (b *nativeBridge) raidActionLocked(method, arg string, save []byte) (any, error) {
	return b.raidActionLockedFrom(method, arg, save, nil)
}

// raidActionLockedFrom is raidActionLocked; a non-nil src binds a raidOpen to
// those checked bytes (raidOpenRemoved).
func (b *nativeBridge) raidActionLockedFrom(method, arg string, save []byte, src *upload.RemovedLogSource) (any, error) {
	if b.raidRulesErr != nil {
		return renderRaidScreenFor(b.app.game, raidScreen{Error: "Raid configuration: " + b.raidRulesErr.Error(), ConfigError: true})
	}
	a := b.app
	if s := a.raidSelection; s != nil && (s.Game != a.game || s.Account != a.account) {
		a.raidSelection = nil
		a.raidRevision++
	}
	selection := raidSelection{Game: a.game, Account: a.account}
	if a.raidSelection != nil {
		selection = *a.raidSelection
	}
	officerPath := ""
	switch method {
	case "raidOpen":
		selection = raidSelection{Game: a.game, Account: a.account, Path: arg}
	case "raidNight":
		index, err := strconv.Atoi(arg)
		if err != nil || index < 0 {
			return renderRaidScreenFor(b.app.game, raidScreen{Error: "invalid night selection"})
		}
		selection.Night = index
	case "raidOfficerFile":
		if arg == "" {
			return renderRaidScreenFor(b.app.game, raidScreen{Error: "choose an officer file path"})
		}
		officerPath = arg
	}
	if a.raidSelection == nil && method != "raidOpen" {
		return renderRaidScreenFor(b.app.game, raidScreen{})
	}
	file, err := openRaidLog(a.game, selection.Path)
	if err != nil {
		return renderRaidScreenFor(b.app.game, raidScreen{Error: err.Error()})
	}
	defer file.Close()
	rebuilt, err := raidRebuilt(file)
	if err != nil {
		return renderRaidScreenFor(b.app.game, raidScreen{Error: err.Error()})
	}
	var scored io.ReadSeeker = file
	if src != nil {
		if err := src.Check(file); err != nil {
			return nil, err
		}
		scored = io.NewSectionReader(file, 0, src.Size)
		raidRemovedChecked(src.Path)
	}
	buildPacks := false
	if m := b.services.uploads; m != nil && !rebuilt { // a pack is a second copy, for upload
		m.SetPackBuilder(raidPackBuilder(b.raidRules))
		status := m.Status()
		buildPacks = status.Linked && status.Enabled && status.IsOfficer && (status.Role == "officer" || status.Role == "admin")
	}
	pages, err := readRaidPagesSelected(scored, save, b.raidRules, officerPath, selection.Night, buildPacks)
	if err != nil {
		return renderRaidScreenFor(b.app.game, raidScreen{Error: err.Error()})
	}
	if len(pages) == 0 {
		return renderRaidScreenFor(b.app.game, raidScreen{Error: "no nights found in this combat log"})
	}
	if method == "raidOpen" {
		// A log often starts with a short visit without a boss: open on the
		// first night that has a night file, or a boss night whose file was
		// refused, so the reason is seen. The visit stays selectable.
		for i := range pages {
			if pages[i].NightFile.Name != "" || pages[i].RefusedBossNight {
				selection.Night = i
				break
			}
		}
	}
	if selection.Night >= len(pages) {
		return renderRaidScreenFor(b.app.game, raidScreen{Error: "invalid night selection"})
	}
	// The file is still the checked log after scoring, and the bytes scored
	// are the removed job's: nothing is saved or queued for a log that grew or
	// changed while it was read, or for bytes that differ from the job's even
	// when the file was put back before this check.
	if src != nil {
		raidRemovedScored(src.Path)
		if err := src.Check(file); err != nil {
			return nil, err
		}
		for i := range pages {
			if err := src.Scored(pages[i].Source.SHA256, pages[i].Source.Bytes); err != nil {
				return nil, err
			}
		}
	}
	var uploadNotices []string
	var saveErr, uploadErr error
	if !rebuilt { // else shown only: neither kept nor published
		saveErr = saveRaidPages(pages, file)
		uploadNotices, uploadErr = b.queueSavedRaidPages(pages, file, save)
	}
	selection.Path = file.Name()
	if method == "raidOpen" || method == "raidNight" {
		a.raidSelection = &selection
		a.raidRevision++
	}
	view := raidScreen{Page: &pages[selection.Night], Selected: selection.Night, LogPath: selection.Path}
	if rebuilt {
		view.Rebuilt = raidRebuiltNote
		if n := len(pages); n > 1 {
			view.Rebuilt = fmt.Sprintf("This report has %d raids. Choose one under Night. ", n) + raidRebuiltNote
		}
	}
	if saveErr != nil && view.Page.SaveError == "" {
		view.Error = "could not save raid results: " + saveErr.Error()
	}
	if uploadErr != nil {
		if view.Error != "" {
			view.Error += "; "
		}
		view.Error += "Guild upload not queued: " + uploadErr.Error()
	}
	for _, notice := range uploadNotices {
		if view.Error != "" {
			view.Error += "; "
		}
		view.Error += notice
	}
	for index, p := range pages {
		view.Nights = append(view.Nights, raidNightChoice{Index: index, Label: fmt.Sprintf("%s — %s", p.Title, p.Date)})
	}
	return renderRaidScreenFor(b.app.game, view)
}

// Like the existing folder chooser, the native picker runs on the UI thread.
// Do not hold App.mu across it; re-admit afterwards and reject stale choices,
// including an account switch away and back or a different night opened meanwhile.
func (b *nativeBridge) chooseRaidFile(kind string) (any, error) {
	return b.chooseRaidFileWith(kind, b.services.chooseFile)
}

// chooseRaidFileWith is chooseRaidFile with another way to come by the file.
func (b *nativeBridge) chooseRaidFileWith(kind string, choose func(context.Context, string) (string, error)) (any, error) {
	a := b.app
	a.mu.Lock()
	a.rescanAccountsLocked()
	// Snapshot before the first admission: it may release App.mu to ask the
	// site, and a change in that gap makes the picker's start stale.
	revision, game, account, selection := a.raidRevision, a.game, a.account, a.raidSelection
	_, relocked, err := b.raidAdmitLocked()
	if relocked && (revision != a.raidRevision || game != a.game || account != a.account || selection != a.raidSelection) {
		a.mu.Unlock()
		return nil, errRaidPickerStale
	}
	if err != nil {
		a.mu.Unlock()
		return nil, err
	}
	if b.raidRulesErr != nil {
		a.mu.Unlock()
		return renderRaidScreenFor(game, raidScreen{Error: "Raid configuration: " + b.raidRulesErr.Error(), ConfigError: true})
	}
	if kind == "officer" && a.raidSelection == nil {
		a.mu.Unlock()
		return renderRaidScreenFor(game, raidScreen{Error: "open a night before choosing an officer file"})
	}
	a.mu.Unlock()
	if choose == nil {
		return renderRaidScreenFor(game, raidScreen{Error: "file chooser is unavailable; paste the file path instead"})
	}
	path, pickErr := choose(b.ctx, kind)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := b.ctx.Err(); err != nil {
		return nil, err
	}
	a.rescanAccountsLocked()
	// A result belongs to the game and account that started the picker; for
	// another one it is stale and no refusal may be latched for it.
	if game != a.game || account != a.account {
		return nil, errRaidPickerStale
	}
	// Admission is rechecked after every picker outcome, failures included, and
	// before the revision check so a stale choice cannot hide a real lock. The
	// picker may have stayed open past the site answer's action age.
	save, relocked, err := b.raidAdmitLocked()
	if relocked && (game != a.game || account != a.account) {
		return nil, errRaidPickerStale
	}
	if err != nil {
		a.raidSelection = nil
		a.raidRevision++
		return nil, err
	}
	if revision != a.raidRevision {
		return nil, errRaidPickerStale
	}
	if pickErr != nil {
		return nil, pickErr
	}
	if path == "" {
		return nil, nil
	}
	method := "raidOpen"
	if kind == "officer" {
		method = "raidOfficerFile"
	}
	return b.raidActionLocked(method, path, save)
}
