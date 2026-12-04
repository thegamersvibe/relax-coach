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

// A per-attempt pause suppresses duplicate abandonment, not owner restart.
var ErrRawAbandoned = errors.New("This upload attempt was stopped. Retry upload or score again to restart it; the local combat log is kept.")

type ownerRestartKey struct{}

func (c *Client) resumeRaw(hash string) error {
	if !validHash(hash) {
		return &Refusal{Code: "invalid_control"}
	}
	c.abandonMu.Lock()
	defer c.abandonMu.Unlock()
	if err := os.Remove(filepath.Join(c.dir, "abandoned-"+hash)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("Could not resume upload state.")
	}
	return nil
}

func (c *Client) rawAllowed(hash string) error {
	if !validHash(hash) {
		return &Refusal{Code: "invalid_control"}
	}
	path := filepath.Join(c.dir, "abandoned-"+hash)
	st, err := os.Lstat(path)
	if err == nil {
		if !st.Mode().IsRegular() || st.Size() > 128 {
			return errors.New("Could not read stopped upload state.")
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return errors.New("Could not read stopped upload state.")
		}
		if string(data) == "abandoned\n" {
			return c.resumeRaw(hash)
		} // migrate old permanent markers
		until, e := time.Parse(time.RFC3339Nano, string(data))
		if e != nil {
			return errors.New("Could not read stopped upload state.")
		}
		if time.Now().Before(until) {
			return ErrRawAbandoned
		}
		return c.resumeRaw(hash)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return errors.New("Could not read upload state; uploads are paused.")
	}
	return nil
}

// AbandonRaw sends at most one best-effort control request. A durable local
// per-attempt marker precedes the request to suppress duplicate cleanup. The
// manager clears it on owner action or after a durable cooldown. No DELETE occurs.
func (c *Client) AbandonRaw(ctx context.Context, hash string) (err error) {
	c.abandonMu.Lock()
	defer c.abandonMu.Unlock()
	defer func() {
		if err != nil {
			log.Printf("Guild upload abandon failed: %s", err)
		}
	}()
	if !validHash(hash) {
		return &Refusal{Code: "invalid_control"}
	}
	// Suppress duplicate cleanup until a new admitted attempt clears the marker.
	if _, e := os.Lstat(filepath.Join(c.dir, "abandoned-"+hash)); e == nil {
		return nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return errors.New("Could not read stopped upload state.")
	}
	path := filepath.Join(c.dir, "raw-"+hash+".json")
	st, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	} // no start was attempted
	if e != nil || !st.Mode().IsRegular() || st.Size() > int64(limits.Response) {
		return errors.New("Could not read upload state.")
	}
	data, e := os.ReadFile(path)
	var state rawSummary
	if e != nil || json.Unmarshal(data, &state) != nil || state.RawHash != hash {
		return errors.New("Could not read upload state.")
	}
	if state.Status == "complete" {
		return nil
	}
	if e = privateWrite(c.dir, "abandoned-"+hash, []byte(time.Now().Add(time.Minute).Format(time.RFC3339Nano))); e != nil {
		return errors.New("Could not save stopped upload state.")
	}
	var result struct {
		RawHash string `json:"rawHash"`
		Status  string `json:"status"`
	}
	if err = c.request(ctx, "POST", "/api/raid-logs/upload/abandon", map[string]string{"rawHash": hash}, &result, true, false); err != nil {
		return err
	}
	if result.RawHash != hash || result.Status != "abandoned" {
		return &Refusal{Code: "unexpected_response"}
	}
	return nil
}
