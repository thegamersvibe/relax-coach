package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// PackInput contains the writer's exact manifest and immutable gzip bytes.
// Paths are logical keys, never native filenames or transmitted client choices.
type PackInput struct {
	NightID  string
	Manifest json.RawMessage
	Parts    []PackPart
}
type PackPart struct {
	Path string
	Gzip []byte
}
type PackRef struct {
	ID     string
	Format int
}

type packFight struct {
	ID string `json:"id"`
	Digest
}
type packExtra struct {
	Kind    string  `json:"kind"`
	FightID *string `json:"fightId"`
	Seq     int     `json:"seq"`
	Digest
}
type packManifest struct {
	FormatVersion int         `json:"formatVersion"`
	Revision      string      `json:"revision"`
	Browse        Digest      `json:"browse"`
	Fights        []packFight `json:"fights"`
	Extras        []packExtra `json:"extras"`
	TotalBytes    int64       `json:"totalBytes"`
}

//go:embed pack-limits.json
var packLimitsJSON []byte
var packLimits = func() (v struct {
	Slice, Base, Total, ExtraRaw, Stored, Response, Control int64
	Extras, Parts                                           int
}) {
	if json.Unmarshal(packLimitsJSON, &v) != nil || v.Slice <= 0 || v.Base <= 0 || v.Total <= 0 || v.ExtraRaw <= 0 || v.Stored <= 0 || v.Response <= 0 || v.Control <= 0 || v.Extras <= 0 || v.Parts <= 0 {
		panic("invalid pack limits")
	}
	return
}()
var packFightID = regexp.MustCompile(`^(?:[a-f0-9]{64}(?::[1-9][0-9]{0,9})?|start:[1-9][0-9]{0,9})$`)
var ErrPackLimit = errors.New("Browse pack exceeds the site's size limit; night and raw uploads are kept.")
var errPackInvalid = errors.New("Browse pack is invalid; night and raw uploads are kept.")

func validatePack(p PackInput) (packManifest, error) {
	var m packManifest
	d := json.NewDecoder(bytes.NewReader(p.Manifest))
	d.DisallowUnknownFields()
	if int64(len(p.Manifest)) > packLimits.Control {
		return m, ErrPackLimit
	}
	if d.Decode(&m) != nil || d.Decode(new(any)) != io.EOF || !validHash(p.NightID) || !hashPattern.MatchString(m.Revision) || (m.FormatVersion != 1 && m.FormatVersion != 2) || m.Fights == nil || len(m.Fights) > 400 {
		return m, errPackInvalid
	}
	var envelope map[string]json.RawMessage
	_ = json.Unmarshal(p.Manifest, &envelope)
	if _, present := envelope["extras"]; m.FormatVersion == 1 && present || m.FormatVersion == 2 && (!present || m.Extras == nil) {
		return m, errPackInvalid
	}
	if len(m.Extras) > packLimits.Extras || len(p.Parts) != 1+len(m.Fights)+len(m.Extras) || len(p.Parts) > packLimits.Parts {
		return m, errPackInvalid
	}
	digests := []Digest{m.Browse}
	paths := []string{"browse.json.gz"}
	seen := map[string]bool{}
	for _, f := range m.Fights {
		if !packFightID.MatchString(f.ID) || seen[f.ID] {
			return m, errPackInvalid
		}
		seen[f.ID] = true
		digests = append(digests, f.Digest)
		paths = append(paths, "fight-"+f.ID+".json.gz")
	}
	seen = map[string]bool{}
	for _, x := range m.Extras {
		if x.Kind != "events" && x.Kind != "auras" && x.Kind != "positions" && x.Kind != "gear" || x.Seq < 0 || x.Seq > 999 || x.FightID != nil && !packFightID.MatchString(*x.FightID) {
			return m, errPackInvalid
		}
		target := "night"
		if x.FightID != nil {
			target = *x.FightID
		}
		path := fmt.Sprintf("x/%s/%s/%03d.json.gz", x.Kind, target, x.Seq)
		if seen[path] {
			return m, errPackInvalid
		}
		seen[path] = true
		paths = append(paths, path)
		digests = append(digests, x.Digest)
	}
	var compressed, baseCompressed, baseRaw int64
	for i, part := range p.Parts {
		desc := digests[i]
		if desc.Bytes > packLimits.Slice {
			return m, ErrPackLimit
		}
		if desc.Bytes < 1 || desc.Bytes != int64(len(part.Gzip)) || desc.SHA256 != fmt.Sprintf("%x", sha256.Sum256(part.Gzip)) || part.Path != "nights/"+p.NightID+"/"+m.Revision+"/"+paths[i] {
			return m, errPackInvalid
		}
		cap := packLimits.Slice
		if i > len(m.Fights) {
			cap = packLimits.ExtraRaw
		}
		z, err := gzip.NewReader(bytes.NewReader(part.Gzip))
		if err != nil {
			return m, errPackInvalid
		}
		n, err := io.Copy(io.Discard, io.LimitReader(z, cap+1))
		_ = z.Close()
		if n > cap {
			return m, ErrPackLimit
		}
		if err != nil {
			return m, errPackInvalid
		}
		compressed += desc.Bytes
		if i <= len(m.Fights) {
			baseCompressed += desc.Bytes
			baseRaw += n
		}
	}
	cap := packLimits.Base
	if m.FormatVersion == 2 {
		cap = packLimits.Total
	}
	if compressed > cap || baseCompressed > packLimits.Base || baseRaw > packLimits.Base {
		return m, ErrPackLimit
	}
	if compressed != m.TotalBytes {
		return m, errPackInvalid
	}
	return m, nil
}

type packSummary struct {
	Revision  string `json:"revision"`
	Status    string `json:"status"`
	Confirmed []int  `json:"confirmed"`
}
type packStartReply struct {
	packSummary
	Uploads []rawWirePart `json:"uploads"`
}

func (*packStartReply) responseBudget() int64 { return packLimits.Response }
func (s packSummary) validate(m packManifest, n int) error {
	if s.Revision != m.Revision || s.Status != "pending" && s.Status != "complete" || s.Confirmed == nil {
		return &Refusal{Code: "unexpected_response"}
	}
	seen := map[int]bool{}
	for _, i := range s.Confirmed {
		if i < 0 || i >= n || seen[i] {
			return &Refusal{Code: "unexpected_response"}
		}
		seen[i] = true
	}
	if s.Status == "complete" && len(s.Confirmed) != n {
		return &Refusal{Code: "unexpected_response"}
	}
	return nil
}
func (c *Client) startPack(ctx context.Context, p PackInput, m packManifest) (packStartReply, error) {
	var s packStartReply
	err := c.request(ctx, "POST", "/api/raid-nights/"+p.NightID+"/pack/start", p.Manifest, &s, true, true)
	if err != nil {
		if packFormatUnavailable(err) {
			return s, &packFormatRefusal{error: err}
		}
		var refusal *Refusal
		if m.FormatVersion == 2 && errors.As(err, &refusal) && refusal.Status == 400 && refusal.Code == "invalid_pack" {
			return s, &packFormatRefusal{error: err, legacyProbe: true}
		}
		return s, err
	}
	if err = s.validate(m, len(p.Parts)); err != nil {
		return s, err
	}
	if len(s.Uploads) != len(p.Parts) {
		return s, &Refusal{Code: "unexpected_response"}
	}
	for i, u := range s.Uploads {
		part := p.Parts[i]
		suffix, ok := strings.CutPrefix(u.Path, strings.TrimSuffix(part.Path, ".gz")+"-")
		if u.Part != i || !ok || !attemptSuffix.MatchString(suffix) || u.Bytes != int64(len(part.Gzip)) || u.SHA256 != fmt.Sprintf("%x", sha256.Sum256(part.Gzip)) {
			return s, &Refusal{Code: "unexpected_response"}
		}
		confirmed := contains(s.Confirmed, i)
		if u.State == "confirmed" {
			if !confirmed || u.SignedURL != "" {
				return s, &Refusal{Code: "unexpected_response"}
			}
		} else if confirmed || u.State != "missing" && u.State != "uploaded" || u.State == "missing" && u.SignedURL == "" || u.State == "uploaded" && u.SignedURL != "" {
			return s, &Refusal{Code: "unexpected_response"}
		}
	}
	return s, nil
}

// UploadPack reconciles every attempt through start. Finish confirms one part;
// the last confirmation completes the pack. No separate final request exists.
func (c *Client) UploadPack(ctx context.Context, p PackInput) error {
	m, err := validatePack(p)
	if err != nil {
		return err
	}
	c.mu.RLock()
	token := c.token
	c.mu.RUnlock()
	ctx = context.WithValue(ctx, nightTokenKey{}, token)
	s, err := c.startPack(ctx, p, m)
	if err != nil {
		return err
	}
	if s.Status == "complete" {
		return nil
	}
	for i, part := range p.Parts {
		if contains(s.Confirmed, i) {
			continue
		}
		u := s.Uploads[i]
		if u.State == "missing" {
			if err = c.put(ctx, u.SignedURL, bytes.NewReader(part.Gzip), int64(len(part.Gzip))); err != nil {
				return err
			}
		}
		var done packSummary
		err = c.request(ctx, "POST", "/api/raid-nights/"+p.NightID+"/pack/finish", struct {
			Revision string `json:"revision"`
			Part     int    `json:"part"`
		}{m.Revision, i}, &done, true, true)
		if err != nil {
			return err
		}
		if err = done.validate(m, len(p.Parts)); err != nil {
			return err
		}
		if !contains(done.Confirmed, i) {
			return &Refusal{Code: "unexpected_response"}
		}
		for _, previous := range s.Confirmed {
			if !contains(done.Confirmed, previous) {
				return &Refusal{Code: "unexpected_response"}
			}
		}
		s.packSummary = done
	}
	if s.Status != "complete" {
		return &Refusal{Status: 409, Code: "parts_pending"}
	}
	return nil
}
