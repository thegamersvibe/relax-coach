package main

// AH Profit price sync: keeps AH Profit's three generated data files (Data.lua
// prices, FarmData.lua farm planner data, History.lua price history) current
// from the public price feed. It replaces the retired standalone
// AHProfitUpdater.exe.
//
// Scope, on purpose narrow:
//   - Only when <game>/Interface/AddOns/AHProfit is a plain folder holding AH
//     Profit (TOC title checked). The folder is never created.
//   - Only these three file names, from one fixed HTTPS address. AH Profit's
//     code files (.toc and other .lua) are never written or deleted.
//   - A download is written only when it matches the file's one allowed
//     generated shape and its feed time is newer than the copy on disk, so a
//     bad, partial or older answer keeps the current file. Writes are atomic
//     (temporary file in the same folder, then rename).
//   - No SavedVariables, no other addon and nothing outside that folder.
import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

const ahpFeedBase = "https://alsubaie.io/ahprofit/"

// ahpSyncEvery: the feed is rebuilt hourly; the site answers 304 when nothing changed.
var ahpSyncEvery = time.Hour

type ahpFeedFile struct {
	Name, What string
	re         *regexp.Regexp
}

// The exact shapes AH Profit's generator writes (same as the retired updater):
// a comment line, the addon namespace line and one table carrying the feed time.
var ahpFeedFiles = []ahpFeedFile{
	{"Data.lua", "prices", regexp.MustCompile(`\A-- [ -~]{0,200}\nlocal _, ns = \.\.\.\nns\.seed = \{ t = (\d{9,11}), label = "[A-Za-z0-9 ]{1,40}", faction = "(?:Alliance|Horde)", n = (\d{1,6}), flat = \{ [0-9,]+ \} \}\n\z`)},
	{"FarmData.lua", "farm data", regexp.MustCompile(`\A-- [ -~]{0,200}\nlocal _, ns = \.\.\.\nns\.farmData = \{(\d{9,11}),(?:[0-9{},.\-]|"[A-Za-z0-9 '():%.,\-]*")*\}\n\z`)},
	{"History.lua", "price history", regexp.MustCompile(`\A-- [ -~]{0,200}\nlocal _, ns = \.\.\.\nns\.hist = \{(\d{9,11}),(?:[0-9{},]|"[A-Za-z0-9 '():%.,\-]*")*\}\n\z`)},
}

// feedTime is the feed time inside a data file, or 0 when the content is not
// the file's allowed shape.
func (f ahpFeedFile) feedTime(b []byte) int64 {
	if int64(len(b)) > ahpRefMaxBytes {
		return 0
	}
	m := f.re.FindSubmatch(b)
	if m == nil {
		return 0
	}
	t, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		return 0
	}
	return t
}

// ahpSyncStatus is the last price sync outcome, shown on the Farming and
// Updates pages. Zero Checked: no attempt yet.
type ahpSyncStatus struct {
	Game     string
	Off      string    // why sync does not run (-no-update); nothing else is set
	Missing  bool      // AH Profit is not installed (or not recognized): nothing done
	Checked  time.Time // last attempt
	Updated  time.Time // last time this app wrote a newer file
	Feed     time.Time // newest feed time on disk after the attempt
	Written  []string  // files written by the last attempt
	Err      string    // last attempt's first error; other files were still tried
	Busy     bool      // newer data waits for another addon operation; retried soon, not shown
	LastGood time.Time // last attempt without an error
}

// Text is the one-line status for the UI ("" when there is nothing to say).
func (s ahpSyncStatus) Text() string {
	switch {
	case s.Off != "":
		return "AH Profit price updates are off (" + s.Off + ")."
	case s.Missing || s.Checked.IsZero():
		return ""
	}
	feed := ""
	if !s.Feed.IsZero() {
		feed = " Prices on disk are from " + ago(s.Feed) + "."
	}
	if s.Err != "" {
		return "AH Profit price update failed " + ago(s.Checked) + ": " + s.Err + "." + feed + " Retrying every hour."
	}
	out := "AH Profit prices checked " + ago(s.Checked) + "." + feed
	if !s.Updated.IsZero() {
		out += " New data written " + ago(s.Updated) + ": type /reload in game to use it."
	}
	return out
}

type ahpFetcher struct {
	client *http.Client
	base   string
}

func newAHPFetcher() ahpFetcher {
	return ahpFetcher{base: ahpFeedBase, client: &http.Client{Timeout: 60 * time.Second,
		// The feed never redirects; following one could leave the fixed address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

var errAHPNotNewer = errors.New("not newer")

// get returns the file body, or errAHPNotNewer on 304.
func (f ahpFetcher) get(ctx context.Context, name string, have int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.base+name, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RelaxCoach/"+Version+" (+https://github.com/"+Repo+")")
	if have > 0 {
		req.Header.Set("If-None-Match", `"`+strconv.FormatInt(have, 10)+`"`)
	}
	res, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the price site: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotModified:
		return nil, errAHPNotNewer
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("the price site asked to slow down (429)")
	case res.StatusCode == http.StatusServiceUnavailable:
		return nil, errors.New("the price site has no data right now (503)")
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the price site answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, ahpRefMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("download interrupted: %w", err)
	}
	return b, nil
}

var ahprofitAddon = func() extraAddon { a, _ := extraAddonByID("ahprofit"); return a }()

// ahpTarget is the AHProfit folder when it holds AH Profit, else "".
func ahpTarget(game string) string {
	if game == "" {
		return ""
	}
	state, err := extraInstalled(game, ahprofitAddon)
	if err != nil || !state.exists {
		return ""
	}
	return extraTarget(game, ahprofitAddon)
}

// errAHPBusy: another addon operation (or startup restore) owns the AddOns
// folder; the caller retries soon.
var errAHPBusy = errors.New("another addon operation is running")

// ahpClaim admits the write phase like every other addon operation and
// returns its release. nil: no admission needed (tests).
type ahpClaim func() (func(), error)

type ahpDownload struct {
	file ahpFeedFile
	body []byte
	t    int64
}

// syncAHProfitPrices brings the three data files of game's AH Profit up to
// date. Downloads happen first and unclaimed; only when a file is newer is
// the write phase claimed, so an unchanged feed never blocks the user's own
// addon operations. Every file is tried; the first error is reported.
func syncAHProfitPrices(ctx context.Context, f ahpFetcher, game string, now time.Time, claim ahpClaim) ahpSyncStatus {
	st := ahpSyncStatus{Game: game, Checked: now}
	if ahpTarget(game) == "" {
		st.Missing = true
		return st
	}
	var newest int64
	var newer []ahpDownload
	fail := func(file ahpFeedFile, err error) {
		if st.Err == "" {
			st.Err = file.What + ": " + err.Error()
		}
	}
	for _, file := range ahpFeedFiles {
		if ctx.Err() != nil {
			break
		}
		have := ahpLocalTime(game, file, now)
		newest = max(newest, have)
		b, err := f.get(ctx, file.Name, have)
		if errors.Is(err, errAHPNotNewer) {
			continue
		}
		if err != nil {
			fail(file, err)
			continue
		}
		t := file.feedTime(b)
		if t == 0 {
			fail(file, errors.New("the download is not a valid data file; kept the old one"))
			continue
		}
		if t > now.Unix()+86400 {
			fail(file, errors.New("the download has a feed time in the future; kept the old one"))
			continue
		}
		if t > have {
			newer = append(newer, ahpDownload{file, b, t})
		}
	}
	if len(newer) > 0 && ctx.Err() == nil {
		if claim != nil {
			release, err := claim()
			if errors.Is(err, errAHPBusy) {
				st.Busy = true
				return st
			}
			if err != nil {
				st.Err = err.Error()
				return st
			}
			defer release()
		}
		// Serialized with the AH Profit installer; the folder is checked again
		// because an install may have replaced or removed it meanwhile.
		extraInstallMutex.Lock()
		defer extraInstallMutex.Unlock()
		dir := ahpTarget(game)
		if dir == "" {
			st.Err = "AH Profit is no longer installed"
			return st
		}
		for _, d := range newer {
			if cur := ahpLocalTime(game, d.file, now); d.t <= cur {
				newest = max(newest, cur)
				continue
			}
			if err := ahpWriteAtomic(filepath.Join(dir, d.file.Name), d.body); err != nil {
				fail(d.file, err)
				continue
			}
			newest = max(newest, d.t)
			st.Written = append(st.Written, d.file.Name)
		}
	}
	if newest > 0 {
		st.Feed = time.Unix(newest, 0)
	}
	if len(st.Written) > 0 {
		st.Updated = now
	}
	if st.Err == "" {
		st.LastGood = now
	}
	return st
}

// ahpLocalTime is the usable feed time on disk (0: missing or not valid).
// Apply the download's one-day clock margin here too: an already-poisoned local
// time must neither freeze replacement nor advertise misleading freshness.
// The file itself stays untouched until a valid download takes the write path.
func ahpLocalTime(game string, file ahpFeedFile, now time.Time) int64 {
	s, _, err := readAddonFile(game, "AHProfit", file.Name)
	if err != nil {
		return 0
	}
	t := file.feedTime([]byte(s))
	if t > now.Unix()+86400 {
		return 0
	}
	return t
}

// ahpWriteAtomic replaces path with b through a temporary file in the same
// folder. An existing link or non-regular file is never written through.
func ahpWriteAtomic(path string, b []byte) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a plain file; not replaced", filepath.Base(path))
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".relaxcoach-prices-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("could not write %s: %w", filepath.Base(path), err)
	}
	return nil
}
