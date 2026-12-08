// Package browse builds revision-bound log-browser objects in memory. It performs
// no direct I/O, segmentation, classification, scoring, or upload.
package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type Input struct {
	// FormatVersion defaults to 2. Version 1 omits extensions and retained spans.
	FormatVersion int
	// IncludeSpecs is an explicit reader-readiness gate for the identity/output-
	// baseline extension; production sets it from result.SpecsReaderReady (on
	// from 1.9.4), together with Result.IncludeSpecs for optional night
	// baselineEntries. Ignored for format 1.
	IncludeSpecs bool
	// IncludeFightTime is a reader-readiness gate, off in production until the
	// site's strict reader accepts the optional summary field fightTimeMs (the
	// pinned reader refuses unknown keys). Ignored for format 1.
	IncludeFightTime bool
	// IncludeCoverageDetail is the explicit coverage reader-readiness gate;
	// production sets it from result.CoverageDetailReady (on from 1.9.4).
	IncludeCoverageDetail bool
	// IncludeAbsorbs is a second reader-readiness gate, off in production until
	// the site reader accepts the shield-absorb fields: fight player-row
	// `absorbs` and `abilities.absorbs`, and fight `unattributedAbsorbs` and
	// `skippedAbsorbs`.
	// Ignored for format 1. Producers pass score.AbsorbsReaderReady, the one
	// release switch that also gates the night file's absorb evidence; the
	// release flips that constant after the reader is deployed.
	IncludeAbsorbs bool
	// LoadFight replays detached details captured during scoring, one fight at a time.
	// Nil uses Result.Fights directly. It must return the exact original fight.
	LoadFight func(id string) (model.Fight, error)
	// Activity shares measured facts between formats of the same immutable input.
	// Nil measures directly; initialize a fresh cache for each serial build.
	Activity        ActivityCache
	Config          cfg.Config // same snapshot used for scoring; supplies activity timing
	Result          result.Input
	NightFile       result.File // exact bytes returned by result.Encode for Result
	Engine          string
	AdvancedLogging bool
	DeathWindowMs   int64 // cfg.Scoring.Death.WindowMs used for this scoring
}
type Digest struct {
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}
type FightDigest struct {
	ID string `json:"id"`
	Digest
}
type Manifest struct {
	FormatVersion int           `json:"formatVersion"`
	Revision      string        `json:"revision"`
	Browse        Digest        `json:"browse"`
	Fights        []FightDigest `json:"fights"`
	Extras        []ExtraDigest `json:"extras"`
	TotalBytes    int           `json:"totalBytes"`
}

// Part.Number is the pack-local ordinal. Path is a logical Storage key, not a
// native filename (fight ids may contain colons). Both byte slices are detached.
type Part struct {
	Number     int
	Path       string
	JSON, Gzip []byte
}
type Pack struct {
	Manifest     Manifest
	ManifestJSON []byte
	Parts        []Part // browse, then selected fights in night-file order
}

type object = map[string]any
