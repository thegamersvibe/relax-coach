// Package raidworker is the one-shot site's worker client. The raid engine stays
// independent of HTTP, credentials and filesystem orchestration.
package raidworker

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
)

const maxRawBytes int64 = 2 << 30
const maxPartBytes int64 = 40 << 20

var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var tokenPattern = regexp.MustCompile(`^fhw_[A-Za-z0-9_-]{43}$`)
var ErrConfig = errors.New("configuration_invalid")
var ErrProtocol = errors.New("site_protocol_invalid")
var ErrTransfer = errors.New("transfer_incomplete")
var ErrIntegrity = errors.New("part_integrity_failed")
var ErrAuth = errors.New("worker_auth_refused")
var ErrRetry = errors.New("retry_required")
var ErrChanged = errors.New("sources_changed")
var ErrMismatch = errors.New("raw_hash_mismatch")
var ErrBudget = errors.New("budget_exhausted")
var ErrLocal = errors.New("local_state_failed")
var ErrPackUnavailable = errors.New("pack_writer_unavailable")
var ErrMemory = errors.New("memory_ceiling_exceeded")
var ErrParseBudget = errors.New("engine_input_budget_exceeded")
var ErrMembership = errors.New("insufficient_matching_sources")

type Object struct {
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
type RawPart struct {
	Object
	RawSHA256 string `json:"rawSha256"`
	RawBytes  int64  `json:"rawBytes"`
}
type Manifest struct {
	FormatVersion int       `json:"formatVersion"`
	RawHash       string    `json:"rawHash"`
	RawBytes      int64     `json:"rawBytes"`
	PartCount     int       `json:"partCount"`
	PartsDigest   string    `json:"partsDigest"`
	Parts         []RawPart `json:"parts"`
	NightIDs      []string  `json:"nightIds"`
	Logger        string    `json:"logger"`
	Header        string    `json:"header,omitempty"`
	FirstLineTime string    `json:"firstLineTime,omitempty"`
	LastLineTime  string    `json:"lastLineTime,omitempty"`
	Index         *Object   `json:"index,omitempty"`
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
	TotalBytes    int64         `json:"totalBytes"`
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
func (m Manifest) validate() error {
	if m.FormatVersion != 1 || !validHash(m.RawHash) || m.RawHash == digest(nil) || m.RawBytes < 1 || m.RawBytes > maxRawBytes || m.PartCount != len(m.Parts) || m.PartCount < 1 || m.PartCount > 60 || len(m.NightIDs) < 1 || len(m.NightIDs) > 100 || len(m.Logger) == 0 || len(m.Logger) > 1024 {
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
		if !validHash(p.SHA256) || !validHash(p.RawSHA256) || p.Bytes < 1 || p.Bytes > maxPartBytes || p.RawBytes < 1 || p.RawBytes > maxRawBytes {
			return ErrProtocol
		}
		n += p.RawBytes
		hashes = append(hashes, p.RawSHA256)
	}
	if n != m.RawBytes || digest([]byte(strings.Join(hashes, "\n"))) != m.PartsDigest {
		return ErrProtocol
	}
	return nil
}
