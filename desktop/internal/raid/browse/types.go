// Package browse builds revision-bound log-browser objects in memory. It performs
// no I/O, segmentation, classification, scoring, or upload.
package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type Input struct {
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
	Extras        []ExtraDigest `json:"extras,omitempty"`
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
