package raidworker

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
)

type observation struct {
	Hash  string
	Bytes int64
}

// observe uses one whole-file SHA-256, distinct from compressed and raw-part
// digests. CRC/truncation and transport failures never become mismatch reports.
// A sink, when supplied, receives the exact decompressed bytes, never text.
func (c *client) observe(ctx context.Context, s Source, sink io.Writer) (observation, error) {
	return c.observeRefreshing(ctx, s, sink, nil)
}
func (c *client) observeRefreshing(ctx context.Context, s Source, sink io.Writer, refresh func() (Source, error)) (observation, error) {
	if e := s.Manifest.validateStored(); e != nil {
		return observation{}, e
	}
	if len(s.Parts) < s.Manifest.PartCount {
		return observation{}, ErrProtocol
	}
	whole := sha256.New()
	var total int64
	buf := make([]byte, 256<<10)
	for i, p := range s.Manifest.Parts {
		if e := ctx.Err(); e != nil {
			return observation{}, ErrBudget
		}
		if i > 0 && refresh != nil {
			fresh, e := refresh()
			if e != nil {
				return observation{}, e
			}
			if !sameSnapshot(originals{Sources: []Source{s}}, originals{Sources: []Source{fresh}}) {
				return observation{}, ErrChanged
			}
			s = fresh
		}
		d := s.Parts[i]
		if d.Object != p.Object {
			return observation{}, ErrProtocol
		}
		partctx, cancel := context.WithTimeout(ctx, c.timeout)
		body, e := c.download(partctx, d)
		if e != nil {
			cancel()
			return observation{}, e
		}
		compressed := sha256.New()
		limited := &io.LimitedReader{R: io.TeeReader(body, compressed), N: p.Bytes + 1}
		gz, e := gzip.NewReader(limited)
		if e != nil {
			e = partReadFailure(partctx, e)
			body.Close()
			cancel()
			return observation{}, e
		}
		raw := sha256.New()
		writers := []io.Writer{whole, raw}
		if sink != nil {
			writers = append(writers, sink)
		}
		// Missing legacy part lengths use only the remaining whole-file budget.
		// Keep declared per-part checks wherever those fields actually exist.
		cap := s.Manifest.RawBytes - total
		if p.RawBytes > 0 {
			cap = min(cap, p.RawBytes)
		}
		n, e := io.CopyBuffer(io.MultiWriter(writers...), io.LimitReader(gz, cap+1), buf)
		// Reading through EOF validates every concatenated member and its CRC.
		if closeErr := gz.Close(); e == nil {
			e = closeErr
		}
		if e != nil {
			// Before cancel(): once canceled, partctx always reports done.
			e = partReadFailure(partctx, e)
		}
		body.Close()
		cancel()
		consumed := p.Bytes + 1 - limited.N
		if e != nil {
			return observation{}, e
		}
		if n > cap || (p.RawBytes > 0 && n != p.RawBytes) || consumed != p.Bytes || hex.EncodeToString(compressed.Sum(nil)) != p.SHA256 || (p.RawSHA256 != "" && hex.EncodeToString(raw.Sum(nil)) != p.RawSHA256) {
			return observation{}, ErrIntegrity
		}
		total += n
	}
	return observation{hex.EncodeToString(whole.Sum(nil)), total}, nil
}

// partReadFailure classifies a failed read of a source part (its gzip header,
// body or trailer). A read cut off by its context, the run's (deadline or
// shutdown) or the part's own request timeout, is a cut transfer,
// transfer_incomplete: journalCause then journals budget_exhausted at the
// run's deadline, nothing for a shutdown, and transfer_incomplete for a part
// that stalled while the run went on. Only a read nothing cancelled is the
// part's own bytes, part_integrity_failed (a truncated or corrupt part).
// part is the part's request context, read before it is canceled.
func partReadFailure(part context.Context, e error) error {
	if part.Err() != nil || errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
		return ErrTransfer
	}
	return ErrIntegrity
}
func (c *client) verify(ctx context.Context, j Job) (bool, error) {
	if !validHash(j.RawHash) || (j.Source != "single" && j.Source != "merged") {
		return false, ErrProtocol
	}
	var s Source
	if e := c.call(ctx, "upload", map[string]any{"action": "verify_source", "rawHash": j.RawHash, "source": j.Source}, &s); e != nil {
		return false, e
	}
	if s.Manifest.RawHash != j.RawHash || s.Receipt == "" {
		return false, ErrProtocol
	}
	o, e := c.observeRefreshing(ctx, s, nil, func() (Source, error) {
		var fresh Source
		e := c.call(ctx, "upload", map[string]any{"action": "verify_source", "rawHash": j.RawHash, "source": j.Source}, &fresh)
		if e == nil {
			if fresh.Receipt == "" {
				return fresh, ErrProtocol
			}
			s.Receipt = fresh.Receipt
		}
		return fresh, e
	})
	if e != nil {
		return false, e
	}
	var result struct {
		RawHash   string `json:"rawHash"`
		Status    string `json:"status"`
		WholeFile string `json:"wholeFile"`
	}
	e = c.call(ctx, "upload", map[string]any{"action": "verify_result", "receipt": s.Receipt, "observedRawHash": o.Hash, "observedRawBytes": o.Bytes}, &result)
	if e == ErrMismatch {
		return true, nil
	}
	if e == nil && (result.RawHash != j.RawHash || result.Status != "pending" || result.WholeFile != "verified" || o.Hash != s.Manifest.RawHash || o.Bytes != s.Manifest.RawBytes) {
		return false, ErrProtocol
	}
	return false, e
}
