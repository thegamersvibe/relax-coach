package upload

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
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
	_, err := os.Lstat(filepath.Join(c.dir, "abandoned-"+hash))
	if err == nil {
		return ErrRawAbandoned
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
	if err = c.rawAllowed(hash); errors.Is(err, ErrRawAbandoned) {
		return nil
	} else if err != nil {
		return err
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
	if e = privateWrite(c.dir, "abandoned-"+hash, []byte("abandoned\n")); e != nil {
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
