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
	if member, _ := ctx.Value(uploadOnlyMemberKey{}).(bool); in.Found != nil && !member {
		return errors.New(UploadOnlyMembersOnly)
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
	// A job whose start succeeded keeps that start's prep choice: every
	// later pass (the verifying one included) declares exactly it, so the
	// object count, the summaries and the receipt match the site row.
	if saved, ok := ctx.Value(startPrepKey{}).(startPrep); ok {
		in.Prep = saved.Prep
		_, err = c.prepareAndTransfer(ctx, in, true)
		return err
	}
	// The site refuses any start whose manifest differs from the stored row
	// beyond nightIds (upload_conflict; 0048 admits new night ids). A new
	// capture goes only with a first upload. A raw this app holds a complete
	// receipt for re-sends the prep the receipt recorded as sent (none for
	// a prep-less row or a <=1.9.10 receipt), and only with its frozen
	// bytes (the sweeps keep them for the receipt; if they are gone anyway,
	// Prepare declares no prep); the rest of the manifest, night ids
	// included, is always built fresh.
	if prep, complete := c.completeReceipt(source.SHA256); complete {
		in.Prep = prep
	}
	carried, err := c.prepareAndTransfer(ctx, in, false)
	// Without a receipt (another PC, a lost receipt) the stored row may be a
	// prep-less one from <=1.9.9: an upload that declared prep and was
	// refused upload_conflict is retried once, fresh and prep-less.
	var refusal *Refusal
	if carried && errors.As(err, &refusal) && refusal.Code == "upload_conflict" {
		in.Prep = nil
		_, err = c.prepareAndTransfer(ctx, in, false)
	}
	return err
}

// startPrep is a start's prep choice as a job saves it (Prep nil: none).
type startPrep struct {
	Prep *PrepDescriptor `json:"prep,omitempty"`
}

// startPrepKey carries the job's saved startPrep; startPrepSaveKey the
// func(*PrepDescriptor) error that saves the choice of a successful start.
type startPrepKey struct{}
type startPrepSaveKey struct{}

// prepareAndTransfer builds a fresh manifest for in and transfers it,
// reporting whether that manifest declared prep. saved: in.Prep is the
// job's saved start choice, declared as is. Verification sends no object,
// so it declares the saved descriptor even if the frozen copy is gone; a
// pass that may send objects stops instead (ErrPrepVanished), never
// changing the choice.
func (c *Client) prepareAndTransfer(ctx context.Context, in RawInput, saved bool) (bool, error) {
	p, err := Prepare(ctx, filepath.Join(c.dir, "staging"), in, time.Now())
	if err != nil {
		return false, err
	}
	defer p.Close()
	if saved && in.Prep != nil && p.Manifest.Prep == nil {
		if verifying, _ := ctx.Value(verificationKey{}).(bool); !verifying {
			return false, ErrPrepVanished
		}
		d := *in.Prep
		p.Manifest.Prep = &d
	}
	carried := p.Manifest.Prep != nil
	return carried, c.transfer(ctx, p, rawWire{c})
}
