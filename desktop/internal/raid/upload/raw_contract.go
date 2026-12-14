package upload

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// PR #4/#7 wire contract. Attempt identity is the returned UUID-suffixed path;
// there is deliberately no attemptId field in the strict confirm control body.
type rawWire struct{ c *Client }
type rawWirePart struct {
	Part      int    `json:"part"`
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	State     string `json:"state"`
	SignedURL string `json:"signedUrl,omitempty"`
}

var attemptSuffix = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}\.gz$`)

func (w rawWire) start(ctx context.Context, m Manifest) (rawStart, error) {
	var v struct {
		rawSummary
		Uploads      []rawWirePart `json:"uploads"`
		MaxPartBytes int64         `json:"maxPartBytes"`
		MaxRawBytes  int64         `json:"maxRawBytes"`
	}
	if err := w.c.request(ctx, "POST", "/api/raid-logs/upload/start", m, &v, true, true); err != nil {
		return rawStart{}, err
	}
	if err := validateSummary(v.rawSummary, m); err != nil {
		return rawStart{}, err
	}
	if v.MaxPartBytes != PartMaxBytes || v.MaxRawBytes != RawMaxBytes || len(v.Uploads) != rawObjects(m) {
		return rawStart{}, &Refusal{Code: "unexpected_response"}
	}
	out := rawStart{rawSummary: v.rawSummary}
	for i, p := range v.Uploads {
		prefix := fmt.Sprintf("raw/%s/part-%03d-", m.RawHash, i)
		var object Digest
		if i < m.PartCount {
			object = m.Parts[i].Digest
		} else {
			// The site's prep object: raw/<rawHash>/prep.json-<attempt>.gz.
			prefix = fmt.Sprintf("raw/%s/prep.json-", m.RawHash)
			object = Digest{SHA256: m.Prep.SHA256, Bytes: m.Prep.Bytes}
		}
		suffix, ok := strings.CutPrefix(p.Path, prefix)
		if p.Part != i || p.SHA256 != object.SHA256 || p.Bytes != object.Bytes || !ok || !attemptSuffix.MatchString(suffix) {
			return rawStart{}, &Refusal{Code: "unexpected_response"}
		}
		confirmed := contains(v.Confirmed, i)
		if p.State == "confirmed" {
			if !confirmed || p.SignedURL != "" {
				return rawStart{}, &Refusal{Code: "unexpected_response"}
			}
		} else if confirmed || (p.State != "missing" && p.State != "uploaded") || (p.State == "missing" && p.SignedURL == "") || (p.State == "uploaded" && p.SignedURL != "") {
			return rawStart{}, &Refusal{Code: "unexpected_response"}
		}
		out.Parts = append(out.Parts, rawPart{Part: i, Attempt: p.Path, Path: p.Path, State: p.State, URL: p.SignedURL})
	}
	return out, nil
}
func (w rawWire) confirm(ctx context.Context, hash string, part int, _ string) (rawSummary, error) {
	var v rawSummary
	err := w.c.request(ctx, "POST", "/api/raid-logs/upload/confirm", struct {
		RawHash string `json:"rawHash"`
		Part    int    `json:"part"`
	}{hash, part}, &v, true, true)
	return v, err
}
func (w rawWire) finish(ctx context.Context, hash string) (rawSummary, error) {
	var v rawSummary
	err := w.c.request(ctx, "POST", "/api/raid-logs/upload/finish", map[string]string{"rawHash": hash}, &v, true, false)
	if err == nil {
		err = rawStatusRefusal(v.Status)
	}
	return v, err
}

// UploadRaw stages only app-owned gzip parts, then reconciles with site state.
// Ordinary retries reconcile through start. A durable whole-file wait instead
// polls finish; its all-parts-verified phase was validated before being saved.
func (c *Client) UploadRaw(ctx context.Context, in RawInput) error {
	if !c.Linked() {
		return errors.New("Link this app before uploading.")
	}
	if on, _ := ctx.Value(serverScoringKey{}).(bool); in.Found != nil && !on {
		return errors.New(UploadOnlyOff)
	}
	if officer, _ := ctx.Value(uploadOnlyOfficerKey{}).(bool); in.Found != nil && !officer {
		return errors.New(UploadOnlyOfficersOnly)
	}
	if in.Found != nil {
		// Bound to the link whose /me allowed it, as night and pack uploads
		// bind their token: a relink since refuses, and one during the
		// transfer stops it at the next site request.
		c.mu.RLock()
		token, gen := c.token, c.linkGen
		c.mu.RUnlock()
		if want, ok := ctx.Value(linkGenKey{}).(uint64); ok && want != gen {
			return errLinkChanged
		}
		ctx = context.WithValue(context.WithValue(ctx, nightTokenKey{}, token), rawLinkKey{}, gen)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, source, _, err := inputMetadata(in)
	if err != nil {
		return err
	}
	if restart, _ := ctx.Value(ownerRestartKey{}).(bool); restart {
		if err = c.resumeRaw(source.SHA256); err != nil {
			return err
		}
	}
	if err = c.rawAllowed(source.SHA256); err != nil {
		return err
	}
	// The excerpt goes only with a first upload. A raw this app already saw
	// complete (by a build that sent no prep, or with another capture) gets
	// its manifest built fresh without prep: the site refuses any start that
	// differs from the stored row (upload_conflict), and fresh night ids let
	// it see a re-split. A stored manifest is never replayed.
	if in.Prep != nil && c.rawComplete(source.SHA256) {
		in.Prep = nil
	}
	p, err := Prepare(ctx, filepath.Join(c.dir, "staging"), in, time.Now())
	if err != nil {
		return err
	}
	defer p.Close()
	return c.transfer(ctx, p, rawWire{c})
}
