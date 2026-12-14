package upload

import (
	"errors"
)

// PrepDescriptor is the raw manifest's optional prep object, byte for byte
// the site's (raidLogManifest.ts prep: sha256, bytes, rawBytes, each bounded
// by PREP_MAX_BYTES and PREP_MAX_RAW_BYTES) and the worker's PrepObject.
// SHA256 and Bytes describe the exact gzip object; RawBytes is the exact
// decompressed length of the excerpt, never an upper bound.
type PrepDescriptor struct {
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	RawBytes int64  `json:"rawBytes"`
}

// PrepMaxBytes is the site's PREP_MAX_BYTES and PREP_MAX_RAW_BYTES (the
// worker's prepMaxBytes): both the gzip object and the excerpt it holds.
var PrepMaxBytes = limits.Prep

// prepDir holds frozen excerpts beside the queue, one file per descriptor.
const prepDir = "prep"

// ErrPrepOversize is a local omission: the excerpt or its gzip is over the
// site's 1 MiB limit, so the raw upload goes without prep.
var ErrPrepOversize = errors.New("prep_oversize")

// errPrepIntegrity: a manifest declares prep but its frozen bytes are gone or
// differ. The upload stops; it never drops the prep or captures it again.
var errPrepIntegrity = errors.New("The frozen preparation excerpt for this upload is missing or damaged. The upload was not sent.")

func validPrep(d *PrepDescriptor) bool { return true }

// RED stub.
func FreezePrep(dir string, raw []byte) (*PrepDescriptor, error) {
	return nil, errors.New("not implemented")
}

// RED stub.
func frozenPrep(dir string, d PrepDescriptor) ([]byte, error) { return nil, errPrepIntegrity }
