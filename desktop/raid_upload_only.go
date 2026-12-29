package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

const (
	raidUploadOnlyUnavailable = upload.UploadOnlyOff
	raidUploadOnlyMembersOnly = "Only guild members can upload raid logs for the server to process."
	raidUploadOnlyNoRaidNight = "No raid night in this log."
)

// raidUploadCandidate is one raid night a raw upload may name.
type raidUploadCandidate struct {
	logger string // empty when the night identifies no logger
	start  int64  // the night file's start.timeMs
	date   string // the night's page date, for notices
}

// raidUploadGroup picks the one logger a raw upload names, as the site binds a
// single logger and night list to the whole file's raw hash: the logger of the
// most nights, ties to the earliest. It returns the indices of the nights that
// logger logged and a notice for each other night.
func raidUploadGroup(candidates []raidUploadCandidate) (string, []int, []string) {
	counts := map[string]int{}
	for _, c := range candidates {
		if c.logger != "" {
			counts[c.logger]++
		}
	}
	logger := ""
	var earliest int64
	for _, c := range candidates {
		if c.logger != "" && (counts[c.logger] > counts[logger] || counts[c.logger] == counts[logger] && c.start < earliest) {
			logger, earliest = c.logger, c.start
		}
	}
	var keep []int
	var notices []string
	for i, c := range candidates {
		if c.logger == "" {
			notices = append(notices, "Night "+c.date+" not queued: no logger identified")
		} else if c.logger != logger {
			notices = append(notices, "Night "+c.date+" not queued: logged by a different character than the rest of this log")
		} else {
			keep = append(keep, i)
		}
	}
	return logger, keep, notices
}

// uploadOnlyInput is the raw upload today's scoring would queue for this log,
// named by the find pass instead of night files: the same night ids, logger
// choice and notices, no night file and no pack. Found is nil when no raid
// night would be queued.
func (b *nativeBridge) uploadOnlyInput(path string) (upload.RawInput, []string, error) {
	return b.uploadOnlyInputWithin(b.ctx, path)
}

// uploadOnlyInputWithin is uploadOnlyInput, read only while ctx lasts.
func (b *nativeBridge) uploadOnlyInputWithin(ctx context.Context, path string) (upload.RawInput, []string, error) {
	if b.raidRulesErr != nil {
		return upload.RawInput{}, nil, errors.New("Raid configuration: " + b.raidRulesErr.Error())
	}
	file, err := openRaidLog("", path)
	if err != nil {
		return upload.RawInput{}, nil, err
	}
	defer file.Close()
	// The scoring read's limits (log size, one fight's bytes), so the find
	// pass refuses what scoring refuses, with the same message.
	refs, err := pipeline.NightIDs(raidPackReader{ctx, file}, b.raidRules, raidPipelineOptions())
	if err != nil {
		return upload.RawInput{}, nil, err
	}
	// The worker runs the same encoder and fails the whole log when any night's
	// night file is refused (raidworker Analyze), so no night of such a log is
	// ever published: upload-only queues none of it (#163 c).
	for _, r := range refs {
		if r.Refused != "" {
			date := time.UnixMilli(r.RunStartMs).UTC().Format("2 Jan 2006")
			return upload.RawInput{}, nil, errors.New("The server cannot score this combat log: the night file for " + date + " is refused (" + r.Refused + "). Nothing was queued; use Process on this PC.")
		}
	}
	candidates := make([]raidUploadCandidate, len(refs))
	for i, r := range refs {
		candidates[i] = raidUploadCandidate{logger: r.Logger, start: r.StartMs, date: time.UnixMilli(r.RunStartMs).UTC().Format("2 Jan 2006")}
	}
	logger, keep, notices := raidUploadGroup(candidates)
	in := upload.RawInput{Path: file.Name()}
	if len(keep) == 0 {
		return in, notices, nil
	}
	found := &upload.Found{Logger: logger, Source: upload.Digest{SHA256: refs[keep[0]].Source.SHA256, Bytes: refs[keep[0]].Source.Bytes}}
	for _, i := range keep {
		found.NightIDs = append(found.NightIDs, refs[i].ID)
	}
	in.Found = found
	// The excerpt's save is the selected account's, read now; its scope is
	// this same open file, bound by the digest the find pass named.
	in.PrepExcerpt = b.raidPrepExcerpt(in, file, b.app.selectedRaidSave())
	return in, notices, nil
}

// uploadRaidLog is a guild member's Upload log action: refuse unless the
// build's server-scoring switch is on, uploads are linked and on, and a fresh
// /me says the site scores uploaded logs and this device is a guild member's;
// then the find pass, then the raw upload alone.
func (b *nativeBridge) uploadRaidLog(path string) (string, error) {
	m := b.services.uploads
	if m == nil {
		return "", errors.New("Guild uploads are unavailable in this session.")
	}
	s := m.Status()
	if !m.UploadOnlyBuild() {
		return "", errors.New(raidUploadOnlyUnavailable)
	}
	if !s.Linked {
		return "", errors.New("Link this app before uploading.")
	}
	if !s.Enabled {
		return "", errors.New("Uploads are off in Settings.")
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	_, err := m.Officer(ctx)
	cancel()
	if err != nil {
		return "", err
	}
	// The same /me answered the site's switch: off or missing is not offered.
	if !m.ServerScoring() {
		return "", errors.New(upload.UploadOnlySiteOff)
	}
	// Every guild member (member, officer or admin) may; any other role may not.
	if !upload.MemberRole(m.Status().Role) {
		return "", errors.New(raidUploadOnlyMembersOnly)
	}
	if strings.TrimSpace(path) == "" {
		return "", errors.New("Put the combat log in the Combat log box.")
	}
	in, notices, err := b.uploadOnlyInput(path)
	if err != nil {
		return "", err
	}
	if in.Found == nil {
		if len(notices) > 0 {
			return "", errors.New(strings.Join(notices, "; ") + ".")
		}
		return "", errors.New(raidUploadOnlyNoRaidNight)
	}
	if err = b.queueRaidUpload(in); err != nil {
		return "", err
	}
	// A partial success says which nights it left out (#163 d): the status
	// line reports only the queued upload.
	if len(notices) == 0 {
		return "", nil
	}
	nights := fmt.Sprintf("%d raid nights", len(in.Found.NightIDs))
	if len(in.Found.NightIDs) == 1 {
		nights = "1 raid night"
	}
	return "Queued " + nights + " logged by " + in.Found.Logger + ". " + strings.Join(notices, "; ") + ".", nil
}
