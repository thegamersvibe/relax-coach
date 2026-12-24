package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/wclog"
)

const raidRebuiltNote = "This log was rebuilt from a Warcraft Logs report. It covers only the report's pulls, so scores can differ slightly from the original log's. Nothing from it is saved or uploaded to the guild, and the log is deleted when the app closes."

// warcraftLogsClientID is the API client all users of a release share. It stays
// empty here, because Warcraft Logs forbids a client ID in open source code. A
// release build sets it with -ldflags "-X main.warcraftLogsClientID=<id>".
var warcraftLogsClientID string

// raidSharedClientID is the release's client ID, or "" when each user enters
// their own. A malformed one counts as none, so the import stays usable.
func raidSharedClientID() string {
	if id := strings.TrimSpace(warcraftLogsClientID); wclog.ValidClientID(id) {
		return id
	}
	return ""
}

var errRaidRebuiltUpload = errors.New("this log was rebuilt from a Warcraft Logs report; only original combat logs are uploaded to the guild")

// raidReports is the Warcraft Logs client of this Windows user, nil without a
// configuration directory.
func raidReports(open func(string) error) *wclog.Client {
	path := configPath()
	if path == "" {
		return nil
	}
	return &wclog.Client{Dir: filepath.Join(filepath.Dir(path), "warcraftlogs"), Open: open,
		Seal: upload.SealSecret, Unseal: upload.OpenSecret, UserAgent: "RelaxCoach/" + Version,
		Shared: raidSharedClientID() != ""}
}

// cleanRaidReports removes the rebuilt logs except keep.
func cleanRaidReports(keep string) {
	if c := raidReports(nil); c != nil {
		c.Clean(keep)
	}
}

// cleanClosedRaidReports removes the rebuilt logs except the one on screen.
// App.mu is held so no other night can open meanwhile.
func (b *nativeBridge) cleanClosedRaidReports() {
	b.app.mu.Lock()
	defer b.app.mu.Unlock()
	keep := ""
	if s := b.app.raidSelection; s != nil {
		keep = s.Path
	}
	cleanRaidReports(keep)
}

func raidReportClientID() string {
	if c := raidReports(nil); c != nil {
		return c.ClientID()
	}
	return ""
}

// raidImport lets one import run at a time; a newer one replaces it, which is
// also how a user reopens a login page they lost.
type raidImport struct {
	mu     sync.Mutex // held while importing
	next   sync.Mutex // guards cancel
	cancel context.CancelFunc
}

func (r *raidImport) begin(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	r.next.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.cancel = cancel
	r.next.Unlock()
	r.mu.Lock()
	return ctx, func() { r.mu.Unlock(); cancel() }
}

// importRaidReport opens the log rebuilt from a report, under the same
// admission and stale-selection checks as a file chosen in the picker.
func (b *nativeBridge) importRaidReport(arg string) (any, error) {
	var in struct {
		Report   string `json:"report"`
		ClientID string `json:"clientId"`
	}
	dec := json.NewDecoder(strings.NewReader(arg))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected a report link and a client ID")
	}
	if id := raidSharedClientID(); id != "" {
		in.ClientID = id
	}
	// The turn lasts until the page is ready, so a newer import never starts
	// from the state this one is about to change.
	ctx, done := b.reportImport.begin(b.ctx)
	defer done()
	// Only now is it known which log is on screen: the new one, or still the
	// old one when the new one was refused or did not open.
	defer b.cleanClosedRaidReports()
	return b.chooseRaidFileWith("log", func(context.Context, string) (string, error) {
		if ctx.Err() != nil {
			return "", nil // replaced before it started
		}
		path, err := b.services.importReport(ctx, in.Report, in.ClientID)
		if ctx.Err() != nil {
			return "", nil // replaced, even if just finished, or the app is closing
		}
		return path, err
	})
}

// raidRebuilt reports whether the open log was rebuilt; its position is kept.
func raidRebuilt(log io.ReadSeeker) (bool, error) {
	at, err := log.Seek(0, io.SeekCurrent)
	if err != nil {
		return false, err
	}
	if _, err = log.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	rebuilt, err := wclog.IsRebuilt(log)
	if err != nil {
		return false, err
	}
	_, err = log.Seek(at, io.SeekStart)
	return rebuilt, err
}

// raidUploadable refuses a rebuilt log, and one that cannot be checked.
func raidUploadable(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("could not check the combat log: %w", err)
	}
	defer f.Close()
	rebuilt, err := wclog.IsRebuilt(f)
	if err != nil {
		return fmt.Errorf("could not check the combat log: %w", err)
	}
	if rebuilt {
		return errRaidRebuiltUpload
	}
	return nil
}
