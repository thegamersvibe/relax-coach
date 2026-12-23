package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Construction is local-only. Start is called explicitly by the native host;
// the manager then gates every site request on the persisted switch and link.
func newGuildUploads(base, dir string) (*upload.Manager, companionLinker, error) {
	c, err := upload.NewClientWithVersions(base, dir, Version, upload.NightSchemaVersion)
	if err != nil {
		return nil, nil, err
	}
	return guildUploadsWith(c, dir)
}
func guildUploadsWith(c *upload.Client, dir string) (*upload.Manager, companionLinker, error) {
	m, err := upload.NewManager(dir, c)
	if err != nil {
		return nil, nil, err
	}
	return m, c, nil
}

// guildUploadDir is the private upload folder beside config.json ("" if unknown).
func guildUploadDir() string {
	config := configPath()
	if config == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(config), "guild-upload")
}

// The manager reuses the client the start-up baseline read already opened.
func newDefaultGuildUploads() (*upload.Manager, companionLinker, error) {
	c, err := defaultGuildClient()
	if err != nil {
		return nil, nil, err
	}
	return guildUploadsWith(c, guildUploadDir())
}

type companionLinker interface {
	StartLink(context.Context) (upload.Link, error)
	PollLink(context.Context, upload.Link) (bool, error)
}
type nativeUploadStatus struct {
	upload.Status
	Linking     bool
	LinkMessage string
	Seq         uint64
	// Result is an action's own outcome for the Settings result line, set
	// only when it has more to say than the status line (#163 d).
	Result string `json:",omitempty"`
}

func (b *nativeBridge) uploadStatus() nativeUploadStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.uploadSeq++
	s := nativeUploadStatus{Linking: b.uploadLinking, LinkMessage: b.uploadLinkMessage, Seq: b.uploadSeq}
	if b.services.uploads != nil {
		s.Status = b.services.uploads.Status()
	}
	return s
}
func (b *nativeBridge) uploadAction(method, arg string) (any, error) {
	m := b.services.uploads
	if m == nil {
		return nil, errors.New("Guild uploads are unavailable in this session.")
	}
	switch method {
	case "guildUploadNotice":
		return m.TakeNotice()
	case "guildUploadStatus":
		return b.uploadStatus(), nil
	case "setRaidUpload":
		if arg != "true" && arg != "false" {
			return nil, errors.New("expected true or false")
		}
		if err := m.SetEnabled(arg == "true"); err != nil {
			return nil, err
		}
		if arg == "false" {
			b.mu.Lock()
			if b.uploadLinkCancel != nil {
				b.uploadLinkCancel()
			}
			b.mu.Unlock()
		}
	case "linkCompanion":
		if err := b.linkCompanion(); err != nil {
			return nil, err
		}
	case "retryRaidUpload":
		if err := m.Retry(); err != nil {
			return nil, err
		}
	case "uploadRaidLog":
		result, err := b.uploadRaidLog(arg)
		if err != nil {
			return nil, err
		}
		s := b.uploadStatus()
		s.Result = result
		return s, nil
	case "queueRaidUpload":
		var paths struct {
			NightPath string `json:"nightPath"`
			LogPath   string `json:"logPath"`
		}
		dec := json.NewDecoder(strings.NewReader(arg))
		dec.DisallowUnknownFields()
		if dec.Decode(&paths) != nil || dec.Decode(new(any)) != io.EOF || paths.NightPath == "" || paths.LogPath == "" {
			return nil, errors.New("Choose a saved raid night JSON file (night-*.json or raid-*.json) and its combat log.")
		}
		st, err := os.Lstat(paths.NightPath)
		if err != nil || !st.Mode().IsRegular() || st.Size() > int64(upload.NightMaxRawBytes) {
			return nil, errors.New("Night file must be a readable JSON file no larger than 32 MiB.")
		}
		f, err := os.Open(paths.NightPath)
		if err != nil {
			return nil, errors.New("Could not read night file.")
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(upload.NightMaxRawBytes)+1))
		_ = f.Close()
		if err != nil || len(data) > upload.NightMaxRawBytes {
			return nil, errors.New("Could not read night file within the size limit.")
		}
		if err = b.queueRaidUpload(upload.RawInput{Path: paths.LogPath, Nights: []upload.NightFile{{Name: filepath.Base(paths.NightPath), Bytes: data}}}); err != nil {
			return nil, err
		}
	}
	return b.uploadStatus(), nil
}

// scoreRemovedLog is "Score on this PC" beside an upload-only removal notice:
// the normal score-then-queue path (Raids → Open path with the removed job's
// combat log, which saves its night files and queues its eligible raid
// nights) for that log, once. The Raids view's own checks still apply. Only
// the bytes checked against the removed job are scored (raidOpenRemoved): a
// log that grew or changed since is refused.
func (b *nativeBridge) scoreRemovedLog() (any, error) {
	m := b.services.uploads
	if m == nil {
		return nil, errors.New("Guild uploads are unavailable in this session.")
	}
	src, err := m.TakeRemovedLogSource()
	if err != nil {
		return nil, err
	}
	if src.Path == "" {
		return nil, errors.New("The removed job's combat log is no longer known. Put it in the Combat log box under Upload existing saved files and leave the night file empty.")
	}
	scoreRemovedLogChecked(src.Path)
	return b.raidOpenRemoved(src)
}

// scoreRemovedLogChecked runs after Score on this PC checked the removed log
// and before it is scored; tests use it to change the file in between.
var scoreRemovedLogChecked = func(string) {}

// The scoring adapter calls this after successfully writing raid-kind night files.
// The seam accepts bytes and filename, not result/scorer types; HTTP is asynchronous.
// Existing saved files use the same seam through the Settings action above.
func (b *nativeBridge) queueRaidUpload(in upload.RawInput) error {
	if b.services.uploads == nil {
		return errors.New("Guild uploads are unavailable in this session.")
	}
	if err := raidUploadable(in.Path); err != nil {
		return err
	}
	return b.services.uploads.Enqueue(in)
}
func (b *nativeBridge) linkCompanion() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errors.New("Application is closing.")
	}
	if b.uploadLinking {
		return nil
	}
	if b.services.uploads == nil || !b.services.uploads.Status().Enabled {
		return errors.New("Uploads are off in Settings. Turn them on before linking.")
	}
	if b.services.linker == nil || b.services.open == nil {
		return errors.New("Site linking is unavailable.")
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	b.uploadLinkCancel = cancel
	b.uploadLinking = true
	b.uploadLinkMessage = "Opening the site link page…"
	b.workers.Add(1)
	go func() {
		defer b.workers.Done()
		defer cancel()
		message := "Site link did not finish. Start linking again."
		defer func() {
			b.mu.Lock()
			b.uploadLinking = false
			b.uploadLinkCancel = nil
			b.uploadLinkMessage = message
			b.mu.Unlock()
		}()
		link, err := b.services.linker.StartLink(ctx)
		if err != nil {
			message = err.Error()
			return
		}
		if validateExternalURL(link.ApproveURL) != nil {
			message = "The site returned an invalid approval link."
			return
		}
		if err = b.services.open(link.ApproveURL); err != nil {
			message = "Could not open the browser. Start linking again."
			return
		}
		b.mu.Lock()
		b.uploadLinkMessage = "Approve code " + link.Code + " on relaxbro.app. Waiting for approval…"
		b.mu.Unlock()
		delay := 2 * time.Second
		for {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			done, e := b.services.linker.PollLink(ctx, link)
			if e != nil {
				var r *upload.Refusal
				if upload.AsRefusal(e, &r) && (r.Status >= 500 || r.Status == 429 || r.Code == "network") {
					if delay < 15*time.Second {
						delay *= 2
					}
					continue
				}
				message = e.Error()
				return
			}
			if done {
				message = "Linked to relaxbro.app."
				b.services.uploads.Wake()
				return
			}
		}
	}()
	return nil
}
