package upload

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Internal attempt model. raw_contract.go is the sole wire-shape adapter.
// A signed capability exists only for a missing immutable attempt object.
type rawPart struct {
	Part                      int
	Attempt, State, URL, Path string
}
type rawSummary struct {
	RawHash   string `json:"rawHash"`
	Status    string `json:"status"`
	Confirmed []int  `json:"confirmed"`
}
type rawStart struct {
	rawSummary
	Parts []rawPart
}
type rawRemote interface {
	start(context.Context, Manifest) (rawStart, error)
	confirm(context.Context, string, int, string) (rawSummary, error)
	finish(context.Context, string) (rawSummary, error)
}

func contains(values []int, n int) bool {
	for _, v := range values {
		if v == n {
			return true
		}
	}
	return false
}

// rawObjects is the number of raw objects the site counts for m: its parts
// and, when declared, the prep object after them (site rawObjects).
func rawObjects(m Manifest) int {
	if m.Prep != nil {
		return m.PartCount + 1
	}
	return m.PartCount
}

// objectBytes is the compressed size of raw object i.
func objectBytes(m Manifest, i int) int64 {
	if i == m.PartCount && m.Prep != nil {
		return m.Prep.Bytes
	}
	return m.Parts[i].Bytes
}

func validateSummary(s rawSummary, m Manifest) error {
	if s.RawHash == m.RawHash {
		if err := rawStatusRefusal(s.Status); err != nil {
			return err
		}
	}
	if s.RawHash != m.RawHash || (s.Status != "pending" && s.Status != "verifying" && s.Status != "complete") {
		return &Refusal{Code: "unexpected_response"}
	}
	seen := map[int]bool{}
	for _, part := range s.Confirmed {
		if part < 0 || part >= rawObjects(m) || seen[part] {
			return &Refusal{Code: "unexpected_response"}
		}
		seen[part] = true
	}
	if (s.Status == "complete" || s.Status == "verifying") && len(s.Confirmed) != rawObjects(m) {
		return &Refusal{Code: "unexpected_response"}
	}
	return nil
}
func validManifest(m Manifest) bool {
	if m.FormatVersion != 1 || !validHash(m.RawHash) || m.RawBytes < 1 || m.RawBytes > RawMaxBytes || m.PartCount < 1 || m.PartCount > MaxParts || len(m.Parts) != m.PartCount || len(m.NightIDs) < 1 || len(m.NightIDs) > 100 || len([]rune(m.Logger)) < 1 || len([]rune(m.Logger)) > 256 {
		return false
	}
	ids := map[string]bool{}
	for _, id := range m.NightIDs {
		if !validHash(id) || ids[id] {
			return false
		}
		ids[id] = true
	}
	var rawBytes int64
	for _, p := range m.Parts {
		if !hashPattern.MatchString(p.SHA256) || p.Bytes < 1 || p.Bytes > PartMaxBytes || !hashPattern.MatchString(p.RawSHA256) || p.RawBytes < 1 || p.RawBytes > RawMaxBytes {
			return false
		}
		rawBytes += p.RawBytes
	}
	return rawBytes == m.RawBytes && m.PartsDigest == orderedPartsDigest(m.Parts)
}

// record writes the local receipt. prep is the descriptor the transferred
// manifest declared; a complete receipt keeps it so a later re-send can
// replay what the site stored (rawReceipt).
func (c *Client) record(s rawSummary, prep *PrepDescriptor) error {
	// A speculative start (or pending reply) cannot erase a verified receipt.
	if s.Status != "complete" {
		path := filepath.Join(c.dir, "raw-"+s.RawHash+".json")
		st, err := os.Lstat(path)
		if err == nil {
			if !st.Mode().IsRegular() || st.Size() > int64(limits.Response) {
				return errors.New("Could not read upload confirmation.")
			}
			data, e := os.ReadFile(path)
			var previous rawSummary
			if e != nil || json.Unmarshal(data, &previous) != nil || previous.RawHash != s.RawHash {
				return errors.New("Could not read upload confirmation.")
			}
			if previous.Status == "complete" {
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return errors.New("Could not read upload confirmation.")
		}
	}
	receipt := rawReceipt{rawSummary: s}
	if s.Status == "complete" && prep != nil {
		d := *prep
		receipt.Prep = &d
	}
	data, _ := json.Marshal(receipt)
	if err := privateWrite(c.dir, "raw-"+s.RawHash+".json", data); err != nil {
		return errors.New("Could not record upload confirmation. The local log is kept.")
	}
	return nil
}
func (c *Client) transfer(ctx context.Context, p *Prepared, remote rawRemote) error {
	if !c.Linked() {
		return errors.New("Link this app before uploading.")
	}
	m := p.Manifest
	if !validManifest(m) {
		return &Refusal{Status: 400, Code: "invalid_manifest"}
	}
	if err := p.Unchanged(time.Now()); err != nil {
		return err
	}
	if err := c.rawAllowed(m.RawHash); err != nil {
		return err
	}
	// Persist before start: a lost response can still leave a pending site row.
	if err := c.record(rawSummary{RawHash: m.RawHash, Status: "pending"}, nil); err != nil {
		return err
	}
	var state rawStart
	var err error
	if verifying, _ := ctx.Value(verificationKey{}).(bool); verifying {
		// Only a validated verifying start or complete verified prefix sets this
		// durable flag. Poll finish directly; never reissue immutable uploads.
		state.rawSummary = rawSummary{RawHash: m.RawHash, Status: "verifying"}
		for i := 0; i < rawObjects(m); i++ {
			state.Confirmed = append(state.Confirmed, i)
		}
	} else {
		state, err = remote.start(ctx, m)
		if err != nil {
			return err
		}
	}
	if err = validateSummary(state.rawSummary, m); err != nil {
		return err
	}
	// The start succeeded with m's prep choice: a managed job saves it
	// before anything else, so its later passes declare the same.
	if save, ok := ctx.Value(startPrepSaveKey{}).(func(*PrepDescriptor) error); ok {
		if err = save(m.Prep); err != nil {
			return err
		}
	}
	if state.Status == "complete" {
		return c.recordStep(ctx, state.rawSummary, m.Prep)
	}
	for i := 0; i < rawObjects(m); i++ {
		rejected := map[string]bool{}
		if contains(state.Confirmed, i) {
			continue
		}
		for attempt := 0; attempt < 3; attempt++ {
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = p.Unchanged(time.Now()); err != nil {
				return err
			}
			var part *rawPart
			for n := range state.Parts {
				if state.Parts[n].Part == i {
					if part != nil {
						return &Refusal{Code: "unexpected_response"}
					}
					part = &state.Parts[n]
				}
			}
			if part == nil || part.Attempt == "" || rejected[part.Attempt] || part.State != "missing" && part.State != "uploaded" || part.State == "uploaded" && part.URL != "" || part.State == "missing" && part.URL == "" {
				return &Refusal{Code: "unexpected_response"}
			}
			if part.State == "missing" {
				f, e := os.Open(p.objectPath(i))
				if e != nil && i == m.PartCount && m.Prep != nil {
					// The start declared prep: never fall back prep-less.
					log.Printf("raid upload: staged preparation excerpt vanished after the start declared it; upload stopped")
					return ErrPrepVanished
				}
				if e != nil {
					return errors.New("Staged upload part is unavailable.")
				}
				// The signed URL carries no device token: an upload-only
				// transfer checks its link again right before the PUT.
				if gen, ok := ctx.Value(rawLinkKey{}).(uint64); ok && gen != c.linkGeneration() {
					_ = f.Close()
					return errLinkChanged
				}
				err = c.put(ctx, part.URL, f, objectBytes(m, i))
				_ = f.Close()
				// Ambiguous PUT stays pending. On the next start, the site distinguishes
				// an existing attempt (confirm next, no URL) from a missing one.
				if err != nil {
					return err
				}
			}
			summary, e := remote.confirm(ctx, m.RawHash, i, part.Attempt)
			if e == nil {
				if err = validateSummary(summary, m); err != nil {
					return err
				}
				if !contains(summary.Confirmed, i) {
					return &Refusal{Code: "unexpected_response"}
				}
				state.rawSummary = summary
				if err = c.recordStep(ctx, summary, m.Prep); err != nil {
					return err
				}
				break
			}
			var refusal *Refusal
			if !errors.As(e, &refusal) || !partMismatch(refusal.Code) || attempt == 2 {
				return e
			}
			rejected[part.Attempt] = true
			if err = pause(ctx, c.backoff*time.Duration(1<<attempt)); err != nil {
				return err
			}
			state, err = remote.start(ctx, m)
			if err != nil {
				return err
			}
			if err = validateSummary(state.rawSummary, m); err != nil {
				return err
			}
			if contains(state.Confirmed, i) {
				break
			}
		}
	}
	if err = p.Unchanged(time.Now()); err != nil {
		return err
	}
	done, err := c.finishRaw(ctx, p, remote, state.Status == "verifying")
	if err != nil {
		return err
	}
	if err = validateSummary(done, m); err != nil {
		return err
	}
	if done.Status != "complete" {
		return &Refusal{Status: 409, Code: "parts_pending"}
	}
	return c.recordStep(ctx, done, m.Prep)
}
func (c *Client) recordStep(ctx context.Context, summary rawSummary, prep *PrepDescriptor) error {
	if err := c.record(summary, prep); err != nil {
		return err
	}
	return rawStepSucceeded(ctx)
}
func partMismatch(code string) bool {
	switch code {
	case "part_hash_mismatch", "object_size_mismatch", "file_too_large", "decompressed_too_large", "invalid_gzip":
		return true
	}
	return false
}
