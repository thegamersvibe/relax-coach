package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

type hostedMeleeSource interface {
	Linked() bool
	FetchMeleeBaseline(context.Context, string) (upload.BaselineReply, error)
}

// refreshHostedMeleeAtStart runs before raid rules load, beside the snapshot
// read. It never fails start, and while score.MeleeCellsReady is false it
// sends nothing.
func refreshHostedMeleeAtStart() {
	if !score.MeleeCellsReady {
		return
	}
	c, err := defaultGuildClient()
	if err != nil {
		return
	}
	dir, err := raidrules.HostedDir()
	if err != nil {
		return
	}
	refreshHostedMelee(context.Background(), score.MeleeCellsReady, c, dir, hostedBaselineTimeout)
}

// refreshHostedMelee asks the site for its W3 melee cells once, within
// timeout, when ready, and keeps them only if this app's loader accepts them.
// Every other answer keeps the cache as it is. Log lines carry codes only.
func refreshHostedMelee(ctx context.Context, ready bool, src hostedMeleeSource, dir string, timeout time.Duration) {
	if !ready || src == nil || !src.Linked() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	reply, err := src.FetchMeleeBaseline(ctx, raidrules.HostedMeleeETag(dir))
	switch {
	case err != nil:
		log.Printf("hosted melee cells: kept the cached copy (%s)", baselineFailure(err))
		return
	case reply.NotModified:
		return
	}
	if _, err = raidrules.StoreHostedMelee(dir, reply.Body); err != nil {
		if errors.Is(err, raidrules.ErrHostedRefused) {
			log.Print("hosted melee cells refused; kept the cached copy")
			return
		}
		log.Print("hosted melee cells: could not save the download; kept the cached copy")
	}
}
