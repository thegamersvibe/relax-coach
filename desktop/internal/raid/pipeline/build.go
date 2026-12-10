package pipeline

import (
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Status says what Build published for one run.
type Status string

const (
	// StatusPublished: the run has a night file. A raid run also has its packs
	// or a PackError.
	StatusPublished Status = "published"
	// StatusNoBossFight: a listed run without a complete boss fight; no night file.
	StatusNoBossFight Status = "no_boss_fight"
	// StatusRefused: the night file failed publication checks (Error says why).
	StatusRefused Status = "refused"
	// StatusNotPublished: an unlisted run, shown locally only.
	StatusNotPublished Status = "not_published"
)

// Night is one run's publishable output.
type Night struct {
	Kind   model.RunKind
	Status Status
	// File is the canonical night file (empty unless StatusPublished).
	File result.File
	// Packs are the browse packs of a published raid run, in Options.PackFormats
	// order (format 1 then 2 by default).
	Packs []upload.PackInput
	// PackError is set when a published raid run has no complete pack set.
	PackError string
	// Error is the publication refusal of a StatusRefused run.
	Error string
	// PrepMatched counts players with a prep report in the run's window. With no
	// prep bytes it is 0 and preparation stock is unmeasured, never missing.
	PrepMatched int
}

// Build is the server and worker entry point: the same read the app makes with
// pack building on, without page display. prep is the RelaxRaid SavedVariables
// text or excerpt and may be empty; c is the resolved rules config.
func Build(raw io.ReadSeeker, prep []byte, c cfg.Config, o Options) ([]Night, error) {
	pages, err := ReadPagesSelected(raw, prep, c, o, "", -1, true)
	if err != nil {
		return nil, err
	}
	out := make([]Night, 0, len(pages))
	for _, p := range pages {
		n := Night{Kind: p.Kind(), Status: StatusNotPublished, PrepMatched: p.PrepPlayers}
		switch {
		case len(p.NightFile.Bytes) > 0:
			n.Status, n.File, n.Packs, n.PackError = StatusPublished, p.NightFile, p.BrowsePacks, p.BrowseError
		case p.NoBossNight != "":
			n.Status = StatusNoBossFight
		case p.NightFileError != "":
			n.Status, n.Error = StatusRefused, p.NightFileError
		}
		out = append(out, n)
	}
	return out, nil
}
