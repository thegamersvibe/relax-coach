package upload

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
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

// ErrPrepVanished: the start declared prep and the site asked for the prep
// object, but its staged bytes are gone. The site row is pending with prep,
// so a prep-less start would conflict: the upload stops (terminal) instead.
var ErrPrepVanished = errors.New("The preparation excerpt this upload declared disappeared before it was sent. The upload has stopped; the local combat log is kept.")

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

// rawReceipt is the local receipt raw-<hash>.json: the site's summary and,
// once complete, the prep descriptor of the manifest the site completed
// (absent when that manifest had none, and in receipts from <=1.9.10). It
// is set from the sent manifest only, never from a site reply. Older
// readers decode it as a rawSummary and ignore prep.
type rawReceipt struct {
	rawSummary
	Prep *PrepDescriptor `json:"prep,omitempty"`
}

// completeReceipt reports whether this app holds a complete receipt for the
// raw (written by record, by this build or an older one) and the prep it
// recorded as sent; an invalid recorded descriptor counts as none.
func (c *Client) completeReceipt(hash string) (*PrepDescriptor, bool) {
	return readCompleteReceipt(c.dir, hash)
}

func readCompleteReceipt(dir, hash string) (*PrepDescriptor, bool) {
	d, complete, _ := readReceiptPrep(dir, hash)
	return d, complete
}

// readReceiptPrep is readCompleteReceipt plus the read error: err is set
// when the receipt exists but is unreadable by readReceipt (the rule record
// and AbandonRaw use: locked, I/O, torn by a crash mid-write, garbage) or its
// prep does not decode, so a sweep can tell "no receipt" from "receipt not
// readable" and keep the copies. A foreign file is no receipt, as before.
func readReceiptPrep(dir, hash string) (*PrepDescriptor, bool, error) {
	r, err := readReceipt(dir, hash)
	if errors.Is(err, errReceiptForeign) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if r == nil {
		return nil, false, nil
	}
	s := rawReceipt{rawSummary: r.rawSummary}
	if len(r.Prep) > 0 && json.Unmarshal(r.Prep, &s.Prep) != nil {
		return nil, false, errReceiptUnreadable
	}
	if s.Status != "complete" {
		return nil, false, nil
	}
	if !validPrep(s.Prep) {
		return nil, true, nil
	}
	return s.Prep, true, nil
}

// prepStaleAge: at start, frozen copies older than this go unless a job
// that is not stopped, or a complete receipt, references them.
const prepStaleAge = 7 * 24 * time.Hour

// cleanPrepLocked deletes frozen prep copies. Every job still in state is
// live: a stopped job can be resumed (its RetryAfter, or the owner's Retry)
// and must then send the same excerpt. So a save (minAge 0) deletes only
// copies no job in state references: a job that succeeds or is refused
// leaves the queue, and its copy goes at the save that ends it. The start
// sweep (minAge > 0) also takes copies that only stopped jobs reference, once
// they are at least minAge old; a resumed job then goes without prep. Only
// <64 lowercase hex>.gz regular files in a real prep directory are touched;
// a copy a complete receipt (raw-<hash>.json naming that hash) records as
// sent is kept by every sweep, so a re-send can replay it with its bytes; it
// becomes collectable when that receipt goes;
// a symlinked prep directory is never followed. Enqueue freezes under m.mu,
// so a copy is never seen before its job.
func (m *Manager) cleanPrepLocked(minAge time.Duration) {
	live, stopped := map[string]bool{}, map[string]bool{}
	for _, j := range m.state.Jobs {
		if j.Input.Prep == nil {
			continue
		}
		if j.Stopped {
			stopped[j.Input.Prep.SHA256+".gz"] = true
		} else {
			live[j.Input.Prep.SHA256+".gz"] = true
		}
	}
	dir := filepath.Join(m.dir, prepDir)
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return
	}
	// Fail closed: a copy is deleted only when every receipt was read. A
	// receipt held open by another program (scanner, backup) or a directory
	// read error skips this sweep; the next save or start sweeps again.
	receipts, err := os.ReadDir(m.dir)
	if err != nil {
		return
	}
	for _, e := range receipts {
		name, raw := strings.CutPrefix(e.Name(), "raw-")
		hash, isJSON := strings.CutSuffix(name, ".json")
		if !raw || !isJSON || !e.Type().IsRegular() || !hashPattern.MatchString(hash) {
			continue
		}
		d, _, err := readReceiptPrep(m.dir, hash)
		if err != nil {
			return
		}
		if d != nil {
			live[d.SHA256+".gz"] = true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if live[name] || !e.Type().IsRegular() || !strings.HasSuffix(name, ".gz") || !hashPattern.MatchString(strings.TrimSuffix(name, ".gz")) {
			continue
		}
		if stopped[name] && minAge <= 0 {
			continue
		}
		if minAge > 0 {
			info, err := e.Info()
			if err != nil || m.now().Sub(info.ModTime()) < minAge {
				continue
			}
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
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
