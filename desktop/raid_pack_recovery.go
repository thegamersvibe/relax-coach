package main

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Deferred officer admission and a content refusal may require another scoring
// replay. Never substitute a newly scored revision for the accepted night.
func raidPackBuilder(c cfg.Config) func(context.Context, upload.RawInput, upload.NightFile) ([]upload.PackInput, error) {
	return func(ctx context.Context, in upload.RawInput, night upload.NightFile) ([]upload.PackInput, error) {
		file, err := openRaidLog("", in.Path)
		if err != nil {
			return nil, errors.New("the source log is unavailable for a pack rebuild; score the night again.")
		}
		defer file.Close()
		pages, err := readRaidPagesSelected(raidPackReader{ctx, file}, nil, c, "", -1, true)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, errors.New("the source log could not be replayed for a pack rebuild; score the night again.")
		}
		for _, p := range pages {
			if !bytes.Equal(p.NightFile.Bytes, night.Bytes) {
				continue
			}
			if len(p.BrowsePacks) == 0 {
				if p.BrowseError != "" {
					return nil, errors.New(p.BrowseError)
				}
				return nil, errors.New("the accepted night has no rebuildable browse pack.")
			}
			return p.BrowsePacks, nil
		}
		return nil, errors.New("the rebuilt night differs from the accepted revision; score the night again.")
	}
}

type raidPackReader struct {
	ctx context.Context
	io.ReadSeeker
}

func (r raidPackReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.ReadSeeker.Read(p)
}
func (r raidPackReader) Seek(offset int64, whence int) (int64, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.ReadSeeker.Seek(offset, whence)
}
