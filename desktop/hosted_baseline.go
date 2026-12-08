package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// The start-up read of the site's foreverlogs snapshot never waits longer than this.
const hostedBaselineTimeout = 5 * time.Second

type hostedBaselineSource interface {
	Linked() bool
	FetchBaseline(context.Context, string) (upload.BaselineReply, error)
}

// defaultGuildClient is the one device-linked client per process: the start-up
// baseline read and guild uploads share its link, base URL and relink notice.
var defaultGuildClient = sync.OnceValues(func() (*upload.Client, error) {
	dir := guildUploadDir()
	if dir == "" {
		return nil, errors.New("Could not locate the app data folder. Guild uploads are paused.")
	}
	return upload.NewClientWithVersions(upload.SiteURL, dir, Version, upload.NightSchemaVersion)
})

// startupBaselineStatus is the start-up status line ("" when there is nothing to say).
var startupBaselineStatus string

// refreshHostedBaselineAtStart runs before raid rules load. It never fails start.
func refreshHostedBaselineAtStart() {
	c, err := defaultGuildClient()
	if err != nil {
		return
	}
	dir, err := raidrules.HostedDir()
	if err != nil {
		return
	}
	startupBaselineStatus = refreshHostedBaseline(context.Background(), c, dir, hostedBaselineTimeout)
}

// refreshHostedBaseline asks the site for its snapshot once, within timeout, and
// keeps it only if this app's loader accepts it. Every other answer (not linked,
// offline, timeout, 304, 404 no_baseline, refusal) keeps the cache as it is. The
// return value is the status line: set only for a refused download. Log lines
// carry codes only, never the device link or the site URL.
func refreshHostedBaseline(ctx context.Context, src hostedBaselineSource, dir string, timeout time.Duration) string {
	if src == nil || !src.Linked() {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	reply, err := src.FetchBaseline(ctx, raidrules.HostedETag(dir))
	switch {
	case errors.Is(err, upload.ErrBaselineRefused):
		return refusedBaseline(nil)
	case err != nil:
		log.Printf("hosted baseline: kept the cached copy (%s)", baselineFailure(err))
		return ""
	case reply.NotModified:
		return ""
	}
	if _, err = raidrules.StoreHosted(dir, reply.Body); err != nil {
		if errors.Is(err, raidrules.ErrHostedRefused) {
			return refusedBaseline(reply.Body)
		}
		log.Print("hosted baseline: could not save the download; kept the cached copy")
	}
	return ""
}

var baselineVersion = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}\.[1-9][0-9]{0,8}$`)

// refusedBaseline is the one status line for a download that is not kept.
func refusedBaseline(body []byte) string {
	version := "(unknown version)"
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(body, &v) == nil && baselineVersion.MatchString(v.Version) {
		version = v.Version
	}
	line := "baseline " + version + " refused"
	log.Print("hosted " + line + "; kept the cached copy")
	return line
}

func baselineFailure(err error) string {
	var r *upload.Refusal
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, upload.ErrBaselineNotLinked):
		return "not linked"
	case upload.AsRefusal(err, &r) && r.Status != 0:
		return r.Code + " " + strconv.Itoa(r.Status)
	case upload.AsRefusal(err, &r):
		return r.Code
	}
	return "error"
}
