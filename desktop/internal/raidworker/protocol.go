// Package raidworker is the one-shot site's worker client. The raid engine stays
// independent of HTTP, credentials and filesystem orchestration.
package raidworker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

const maxRawBytes int64 = 2 << 30
const maxPartBytes int64 = 40 << 20
const maxSources = 201 // one baseline plus up to 200 originals

var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var tokenPattern = regexp.MustCompile(`^fhw_[A-Za-z0-9_-]{43}$`)
var ErrConfig = errors.New("configuration_invalid")
var ErrProtocol = errors.New("site_protocol_invalid")
var ErrTransfer = errors.New("transfer_incomplete")
var ErrIntegrity = errors.New("part_integrity_failed")
var ErrAuth = errors.New("worker_auth_refused")
var ErrRetry = errors.New("retry_required")
var errNotFound = errors.New("publication_not_found")
var errPartsPending = errors.New("publication_parts_pending")
var errUploadConflict = errors.New("upload_conflict")

// errServerScored is finish's 409 server_scored: the site scores this night
// itself (its server-scoring switch is on) and keeps its version. Terminal
// for the publication, reported in retired and never counted merged; the
// night is held (holdServerScored) because waiting keeps offering it.
var errServerScored = errors.New("server_scored")

// errInvalidAction: the site does not know an upload action (400
// invalid_action), e.g. restart before S-C.2.
var errInvalidAction = errors.New("invalid_action")

// errPublicationStale retires a pending publication another worker build
// journaled when the site cannot restart it (no S-C.2).
var errPublicationStale = errors.New("publication_stale")

// errStartUnacked marks, inside reconciliation only, a finish complete for an
// entry whose start the site never acknowledged (StartUnacked, state.go): not
// proof, so the entry is rebuilt or kept. It is never journaled or reported.
var errStartUnacked = errors.New("start_unacknowledged")

// errFinishForbidden is a 403 from upload finish: the site keeps that row for
// another worker token (for example one written before a token rotation). It
// concerns that one publication, never the run's credentials, so it does not
// stop the run the way worker_auth_refused does.
var errFinishForbidden = errors.New("publication_forbidden")

// errAppVersionKept settles a publication whose rebuilt night bytes equal a
// complete verified original that has no worker row (an app upload): start
// answered 409 and finish not_found. The app's version of the night stays; it
// is terminal, reported in retired and never counted merged (merge.go).
var errAppVersionKept = errors.New("app_version_kept")

// errWorkerVersionKept settles a publication whose rebuilt night bytes equal a
// complete verified baseline that is this worker token's own row: start
// answered 409 and finish complete, which the site answers only for this
// token's row: this token's earlier version of the same bytes. That need not
// be another worker binary or format: the same worker and the same raw
// manifest give a different pack revision under other rules. That version
// stays; it is terminal, reported in retired and never counted merged
// (merge.go, worker.go). Rescoring it is the score-job path's work.
var errWorkerVersionKept = errors.New("worker_version_kept")
var ErrChanged = errors.New("sources_changed")
var ErrMismatch = errors.New("raw_hash_mismatch")
var ErrBudget = errors.New("budget_exhausted")
var ErrLocal = errors.New("local_state_failed")
var ErrPackUnavailable = errors.New("pack_writer_unavailable")
var ErrMemory = errors.New("memory_ceiling_exceeded")
var ErrParseBudget = errors.New("engine_input_budget_exceeded")
var ErrMembership = errors.New("insufficient_matching_sources")
var ErrNightIdentity = errors.New("night identity changes when trimmed")
var ErrTrimDifference = errors.New("trimmed night differs from source")

// ErrAmbiguousClock fails a merge or score job when a source's run for the
// night has an ambiguous clock (the app pipeline refuses that run): the night
// is not published without the source, and the source is not dropped.
var ErrAmbiguousClock = errors.New("ambiguous_run_clock")
var ErrSourceLimit = errors.New("source_limit")

type Object struct {
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
type RawPart struct {
	Object
	RawSHA256 string `json:"rawSha256,omitempty"`
	RawBytes  int64  `json:"rawBytes,omitempty"`
}
type Manifest struct {
	FormatVersion int       `json:"formatVersion"`
	RawHash       string    `json:"rawHash"`
	RawBytes      int64     `json:"rawBytes"`
	PartCount     int       `json:"partCount"`
	PartsDigest   string    `json:"partsDigest,omitempty"`
	Parts         []RawPart `json:"parts"`
	NightIDs      []string  `json:"nightIds"`
	Logger        string    `json:"logger"`
	Header        string    `json:"header,omitempty"`
	FirstLineTime string    `json:"firstLineTime,omitempty"`
	LastLineTime  string    `json:"lastLineTime,omitempty"`
	Index         *Object   `json:"index,omitempty"`
	// Prep is the uploader's prep excerpt (site raidLogManifest.ts prep):
	// at most 1 MiB compressed, rawBytes its declared decompressed size.
	Prep *PrepObject `json:"prep,omitempty"`
}

type PrepObject struct {
	Object
	RawBytes int64 `json:"rawBytes"`
}

// Reject malformed present optional fields rather than downgrading them to
// legacy omissions through encoding/json zero values.
func (p *RawPart) UnmarshalJSON(b []byte) error {
	type plain RawPart
	var v plain
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &v) != nil || json.Unmarshal(b, &fields) != nil {
		return ErrProtocol
	}
	if _, ok := fields["rawSha256"]; ok && !validHash(v.RawSHA256) {
		return ErrProtocol
	}
	if _, ok := fields["rawBytes"]; ok && (v.RawBytes < 1 || v.RawBytes > maxRawBytes) {
		return ErrProtocol
	}
	*p = RawPart(v)
	return nil
}
func (m *Manifest) UnmarshalJSON(b []byte) error {
	type plain Manifest
	var v plain
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &v) != nil || json.Unmarshal(b, &fields) != nil {
		return ErrProtocol
	}
	if _, ok := fields["partsDigest"]; ok && !validHash(v.PartsDigest) {
		return ErrProtocol
	}
	*m = Manifest(v)
	return nil
}

type Download struct {
	Object
	Path      string `json:"path"`
	SignedURL string `json:"signedUrl"`
}
type Source struct {
	Role     string     `json:"role,omitempty"`
	Coverage []string   `json:"coverage,omitempty"`
	Manifest Manifest   `json:"manifest"`
	Parts    []Download `json:"parts"`
	Receipt  string     `json:"receipt,omitempty"`
	// Prep is score/source's signed prep object (only there).
	Prep *Download `json:"prep,omitempty"`
}
type Job struct {
	RawHash string `json:"rawHash"`
	Source  string `json:"source"`
}
type SourceResult struct {
	RawHash string `json:"rawHash"`
	Status  string `json:"status"`
}
type FightObject struct {
	Object
	ID string `json:"id"`
}
type PackManifest struct {
	FormatVersion int           `json:"formatVersion"`
	Revision      string        `json:"revision"`
	Browse        Object        `json:"browse"`
	Fights        []FightObject `json:"fights"`
	// Extras is format 2's extras list. A worker pack has no extras, so it is
	// either absent (format 1, the RAID_WORKER_PACK_DIR override) or exactly []
	// (format 2, the worker's own pack); see EmptyExtras.
	Extras     *EmptyExtras `json:"extras,omitempty"`
	TotalBytes int64        `json:"totalBytes"`
}

// EmptyExtras is a format-2 extras list that holds nothing: it is written as
// [] and reads only an empty JSON array. Any extra object fails the decode, so
// a pack carrying extras is refused locally (pack_build_failed) before any
// upload starts. A JSON null leaves the pointer nil, which the format checks
// refuse as a missing list.
type EmptyExtras struct{}

func (EmptyExtras) MarshalJSON() ([]byte, error) { return []byte("[]"), nil }
func (*EmptyExtras) UnmarshalJSON(b []byte) error {
	var list []json.RawMessage
	if json.Unmarshal(b, &list) != nil || list == nil || len(list) != 0 {
		return errPackExtras
	}
	return nil
}

var errPackExtras = errors.New("worker packs carry no extras")

// extrasKeys reports how a manifest names its extras list. encoding/json
// matches field names case-insensitively, so "Extras" or "EXTRAS" would fill
// PackManifest.Extras too; only the exact lowercase key is the contract.
// exact is true when the key "extras" is present (null included); variant is
// true when any other casing of it is present. An unreadable envelope reports
// both, so every caller refuses it.
func extrasKeys(manifest []byte) (exact, variant bool) {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(manifest, &envelope) != nil {
		return true, true
	}
	for k := range envelope {
		if k == "extras" {
			exact = true
		} else if strings.EqualFold(k, "extras") {
			variant = true
		}
	}
	return exact, variant
}

// hasExtrasKey reports whether a manifest names an extras key in any casing
// (null included), which a format-1 manifest must not.
func hasExtrasKey(manifest []byte) bool {
	exact, variant := extrasKeys(manifest)
	return exact || variant
}

type Upload struct {
	Object
	Part      int    `json:"part"`
	Path      string `json:"path"`
	State     string `json:"state"`
	SignedURL string `json:"signedUrl,omitempty"`
}
type DraftUpload struct {
	Path      string `json:"path"`
	State     string `json:"state"`
	SignedURL string `json:"signedUrl,omitempty"`
	MaxBytes  int64  `json:"maxBytes"`
}
type Started struct {
	RawHash     string       `json:"rawHash"`
	Status      string       `json:"status"`
	Uploads     []Upload     `json:"uploads"`
	PackUploads []Upload     `json:"packUploads"`
	NightUpload *DraftUpload `json:"nightUpload"`
}

func digest(b []byte) string  { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func validHash(h string) bool { return hashPattern.MatchString(h) }

// validate is strict admission for new worker outputs. Stored inputs may lack
// raw-part descriptors, but a fully populated current manifest stays strict.
func (m Manifest) validate() error       { return m.validateRaw(false) }
func (m Manifest) validateStored() error { return m.validateRaw(true) }
func (m Manifest) validateRaw(stored bool) error {
	if m.FormatVersion != 1 || !validHash(m.RawHash) || m.RawHash == digest(nil) || m.RawBytes < 1 || m.RawBytes > maxRawBytes || m.PartCount != len(m.Parts) || m.PartCount < 1 || m.PartCount > maxRawParts || len(m.NightIDs) < 1 || len(m.NightIDs) > 100 || len(m.Logger) == 0 || len(m.Logger) > 1024 {
		return ErrProtocol
	}
	legacy := m.PartsDigest == ""
	for _, p := range m.Parts {
		legacy = legacy || p.RawSHA256 == "" || p.RawBytes == 0
	}
	if legacy && !stored || m.PartsDigest != "" && !validHash(m.PartsDigest) {
		return ErrProtocol
	}
	n := int64(0)
	hashes := []string{}
	ids := map[string]bool{}
	for _, id := range m.NightIDs {
		if !validHash(id) || id == digest(nil) || ids[id] {
			return ErrProtocol
		}
		ids[id] = true
	}
	for _, p := range m.Parts {
		if !validHash(p.SHA256) || (p.RawSHA256 != "" && !validHash(p.RawSHA256)) || p.Bytes < 1 || p.Bytes > maxPartBytes || p.RawBytes < 0 || p.RawBytes > maxRawBytes {
			return ErrProtocol
		}
		n += p.RawBytes
		hashes = append(hashes, p.RawSHA256)
	}
	if !legacy && (n != m.RawBytes || digest([]byte(strings.Join(hashes, "\n"))) != m.PartsDigest) {
		return ErrProtocol
	}
	return nil
}
