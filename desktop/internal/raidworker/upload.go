package raidworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
)

func (c *client) downloadFile(ctx context.Context, d Download, path string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if d.Bytes < 1 || d.Bytes > maxPartBytes {
		return ErrProtocol
	}
	body, e := c.download(ctx, d)
	if e != nil {
		return e
	}
	defer body.Close()
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return ErrLocal
	}
	h := sha256.New()
	n, e := io.CopyBuffer(io.MultiWriter(f, h), io.LimitReader(body, d.Bytes+1), make([]byte, 256<<10))
	ce := f.Close()
	if e != nil || ce != nil {
		return ErrTransfer
	}
	if n != d.Bytes || hex.EncodeToString(h.Sum(nil)) != d.SHA256 {
		return ErrIntegrity
	}
	return nil
}
func (c *client) put(ctx context.Context, url, path string) error {
	if !safeURL(url) {
		return ErrProtocol
	}
	f, e := os.Open(path)
	if e != nil {
		return ErrLocal
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return ErrLocal
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	r, e := http.NewRequestWithContext(ctx, "PUT", url, f)
	if e != nil {
		return ErrProtocol
	}
	r.ContentLength = st.Size()
	r.Header.Set("Content-Type", "application/gzip")
	r.Header.Set("x-upsert", "false")
	resp, e := c.http.Do(r)
	if e != nil {
		return ErrTransfer
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrRetry
	}
	return nil
}

// validUploads reports whether a start reply's part descriptors are the ones
// uploadParts acts on: one per object, in order, each confirmed or uploaded
// (no signed URL) or missing (a safe signed URL).
func validUploads(ds []Upload, objects []Object) bool {
	if len(ds) != len(objects) {
		return false
	}
	for i, d := range ds {
		if d.Part != i || d.Object != objects[i] || d.Path == "" {
			return false
		}
		switch d.State {
		case "confirmed", "uploaded":
			if d.SignedURL != "" {
				return false
			}
		case "missing":
			if !safeURL(d.SignedURL) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// validNightUpload reports whether a start reply's night descriptor is one
// merge acts on. None at all is the site's retry (merge.go), not a refusal.
func validNightUpload(d *DraftUpload) bool {
	if d == nil {
		return true
	}
	switch d.State {
	case "missing":
		return safeURL(d.SignedURL)
	case "uploaded":
		return d.SignedURL == ""
	}
	return false
}

// startAccepted reports whether a start reply for the proposed raw hash is
// the site's acceptance: complete, or pending with valid upload descriptors.
// Only then is the start acknowledged (state.go, StartUnacked).
func startAccepted(started Started, rawObjects, packObjects []Object) bool {
	if started.Status == "complete" {
		return true
	}
	return started.Status == "pending" && validUploads(started.Uploads, rawObjects) && validUploads(started.PackUploads, packObjects) && validNightUpload(started.NightUpload)
}

func (c *client) uploadParts(ctx context.Context, hash, target string, ds []Upload, files []string, objects []Object) error {
	if len(ds) != len(files) || !validUploads(ds, objects) {
		return ErrProtocol
	}
	for i, d := range ds {
		switch d.State {
		case "confirmed":
			continue
		case "missing":
			if e := c.put(ctx, d.SignedURL, files[i]); e != nil {
				return e
			}
		}
		if e := c.call(ctx, "upload", map[string]any{"action": "confirm", "rawHash": hash, "target": target, "part": i}, nil); e != nil {
			return e
		}
	}
	return nil
}

// restart releases this worker's own pending merged row for hash (S-C.2,
// score-publish/CONTRACT.md): its keys are retired, its incomplete pack rows
// abandoned, and the next start is admitted as a first start. Its 2xx reply
// is read as strictly as finish's complete (strictReply over replyKeys): a
// restart retires keys and admits a first start, so {"status":"restarted",
// "error":...} or a "Status" twin must not pass as a plain restarted.
func (c *client) restart(ctx context.Context, hash string) error {
	var r json.RawMessage
	if e := c.call(ctx, "upload", map[string]any{"action": "restart", "rawHash": hash}, &r); e != nil {
		return e
	}
	return replyStatus(r, hash, "restarted")
}

// strictReply reads a deciding 2xx reply: one JSON object with unique keys,
// none of keys in another case and no error key. encoding/json would take the
// last of duplicate keys, match a key in any case and drop an unknown error,
// so such a reply contradicts itself and is refused rather than read.
func strictReply(reply []byte, keys []string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if strictObject(reply, &fields) != nil || foldedReplyKey(fields, keys) {
		return nil, ErrProtocol
	}
	if _, has := fields["error"]; has {
		return nil, ErrProtocol
	}
	return fields, nil
}

// decodeStarted reads a 2xx start reply as strictly as finish's complete
// (strictReply over startReplyKeys): it settles (complete) or acknowledges
// (pending) the start, so {"status":"complete","error":...} or a "Status"
// twin must not reach startAccepted as a plain complete.
func decodeStarted(reply json.RawMessage) (Started, error) {
	var started Started
	if _, e := strictReply(reply, startReplyKeys[:]); e != nil {
		return Started{}, e
	}
	if json.Unmarshal(reply, &started) != nil {
		return Started{}, ErrProtocol
	}
	return started, nil
}

// finishComplete accepts only a complete reply for hash, read with unique,
// exactly named keys (strictReply): it is publication proof (merge.go), so the
// last of duplicate or case-folded keys must not decide it, and an error key
// next to the status contradicts it.
func finishComplete(reply json.RawMessage, hash string) error {
	return replyStatus(reply, hash, "complete")
}

// replyStatus accepts only a reply for hash whose status is want, read by
// strictReply over replyKeys (finish's complete, restart's restarted).
func replyStatus(reply json.RawMessage, hash, want string) error {
	var got, status string
	fields, e := strictReply(reply, replyKeys[:])
	if e != nil {
		return e
	}
	if json.Unmarshal(fields["rawHash"], &got) != nil || json.Unmarshal(fields["status"], &status) != nil || got != hash || status != want {
		return ErrProtocol
	}
	return nil
}
func (c *client) finish(ctx context.Context, hash string) error {
	var r json.RawMessage
	e := c.call(ctx, "upload", map[string]any{"action": "finish", "rawHash": hash}, &r)
	if e == nil {
		return finishComplete(r, hash)
	}
	if e != ErrRetry {
		return e
	}
	// Large merged output may itself be queued for verification. The worker owns
	// this upload, so after reporting actual bytes it also retries its finish.
	bad, ve := c.verify(ctx, Job{hash, "merged"})
	if ve != nil {
		// A verify cut short (the run's end or a stalled part) keeps its
		// transfer class, so journalCause sees the cut, not a retry_required
		// the night would be charged for. Other verify failures stay finish's
		// own retry_required.
		if ve == ErrAuth || errors.Is(ve, ErrTransfer) || errors.Is(ve, ErrBudget) {
			return ve
		}
		return e
	}
	if bad {
		return ErrMismatch
	}
	if e = c.call(ctx, "upload", map[string]any{"action": "finish", "rawHash": hash}, &r); e != nil {
		return e
	}
	return finishComplete(r, hash)
}
