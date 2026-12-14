package upload

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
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

func validPrep(d *PrepDescriptor) bool {
	return d != nil && hashPattern.MatchString(d.SHA256) && d.Bytes >= 1 && d.Bytes <= PrepMaxBytes && d.RawBytes >= 1 && d.RawBytes <= PrepMaxBytes
}

// prepGzip compresses deterministically: a zero gzip header (no name, no
// modification time), so the same excerpt always gives the same object.
func prepGzip(raw []byte) []byte {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	_, _ = z.Write(raw)
	_ = z.Close()
	return buf.Bytes()
}

// FreezePrep compresses one excerpt and stores it privately under dir (the
// upload state directory) before its job is queued, returning the manifest
// descriptor. An empty excerpt is no excerpt; one over either limit is
// ErrPrepOversize. Nothing is truncated.
func FreezePrep(dir string, raw []byte) (*PrepDescriptor, error) {
	if len(raw) == 0 {
		return nil, errors.New("prep_absent")
	}
	if int64(len(raw)) > PrepMaxBytes {
		return nil, ErrPrepOversize
	}
	gz := prepGzip(raw)
	if int64(len(gz)) > PrepMaxBytes {
		return nil, ErrPrepOversize
	}
	h := sha256.Sum256(gz)
	d := &PrepDescriptor{SHA256: hex.EncodeToString(h[:]), Bytes: int64(len(gz)), RawBytes: int64(len(raw))}
	if err := privateWrite(filepath.Join(dir, prepDir), d.SHA256+".gz", gz); err != nil {
		return nil, errors.New("Could not store the preparation excerpt.")
	}
	return d, nil
}

// frozenPrep reads a frozen excerpt back and proves it is the one the
// descriptor names: exact gzip hash and length, exact decompressed length.
func frozenPrep(dir string, d PrepDescriptor) ([]byte, error) {
	if !validPrep(&d) {
		return nil, errPrepIntegrity
	}
	path := filepath.Join(dir, prepDir, d.SHA256+".gz")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != d.Bytes {
		return nil, errPrepIntegrity
	}
	gz, err := os.ReadFile(path)
	if err != nil || int64(len(gz)) != d.Bytes {
		return nil, errPrepIntegrity
	}
	h := sha256.Sum256(gz)
	if hex.EncodeToString(h[:]) != d.SHA256 {
		return nil, errPrepIntegrity
	}
	z, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, errPrepIntegrity
	}
	n, err := io.Copy(io.Discard, io.LimitReader(z, d.RawBytes+1))
	if err != nil || n != d.RawBytes {
		return nil, errPrepIntegrity
	}
	return gz, nil
}
