package pipeline

import (
	"errors"
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
)

// PrepScope is the prep excerpt's trusted scope (EXTRACTION-CONTRACT v1
// section 3.1): the find pass's index read of the same raw bytes (no
// scoring), one ExcerptRun per run with fights, each run's window exactly as
// Prep computes it from its fights and their first-event offsets, its
// roster as Prep collects it, and the logged names that map to two or more
// GUIDs in it. A raid run is declared when its night id is one of declared;
// every declared id must name exactly one raid run of this raw. source is
// the digest the declared runs carry (NightRef.Source), for the caller to
// bind to the queued upload. Any invalid offset or window is an error: no
// excerpt, never one from an estimated window.
func PrepScope(raw io.ReadSeeker, c cfg.Config, o Options, declared []string) ([]prepread.ExcerptRun, model.Source, error) {
	return nil, model.Source{}, errors.New("not implemented")
}
