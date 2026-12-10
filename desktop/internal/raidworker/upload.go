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
func (c *client) uploadParts(ctx context.Context, hash, target string, ds []Upload, files []string, objects []Object) error {
	if len(ds) != len(files) || len(ds) != len(objects) {
		return ErrProtocol
	}
	for i, d := range ds {
		if d.Part != i || d.Object != objects[i] || d.Path == "" {
			return ErrProtocol
		}
		switch d.State {
		case "confirmed":
			if d.SignedURL != "" {
				return ErrProtocol
			}
			continue
		case "uploaded":
			if d.SignedURL != "" {
				return ErrProtocol
			}
		case "missing":
			if e := c.put(ctx, d.SignedURL, files[i]); e != nil {
				return e
			}
		default:
			return ErrProtocol
		}
		if e := c.call(ctx, "upload", map[string]any{"action": "confirm", "rawHash": hash, "target": target, "part": i}, nil); e != nil {
			return e
		}
	}
	return nil
}

// restart releases this worker's own pending merged row for hash (S-C.2,
// score-publish/CONTRACT.md): its keys are retired, its incomplete pack rows
// abandoned, and the next start is admitted as a first start.
func (c *client) restart(ctx context.Context, hash string) error {
	var r struct {
		RawHash string `json:"rawHash"`
		Status  string `json:"status"`
	}
	if e := c.call(ctx, "upload", map[string]any{"action": "restart", "rawHash": hash}, &r); e != nil {
		return e
	}
	if r.RawHash != hash || r.Status != "restarted" {
		return ErrProtocol
	}
	return nil
}

// finishComplete accepts only a complete reply for hash, read with unique,
// exactly named keys: it is publication proof (merge.go), so the last of
// duplicate or case-folded keys must not decide it. A reserved key in another
// case and an error key next to the status contradict the reply; both are
// refused rather than ignored.
func finishComplete(reply json.RawMessage, hash string) error {
	var fields map[string]json.RawMessage
	var got, status string
	if strictObject(reply, &fields) != nil || foldedReplyKey(fields) {
		return ErrProtocol
	}
	if _, has := fields["error"]; has {
		return ErrProtocol
	}
	if json.Unmarshal(fields["rawHash"], &got) != nil || json.Unmarshal(fields["status"], &status) != nil || got != hash || status != "complete" {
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
