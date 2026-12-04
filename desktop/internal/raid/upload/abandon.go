package upload

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
)

// ErrRawAbandoned is terminal: W11 does not permit restarting the same raw hash.
var ErrRawAbandoned = errors.New("This raw upload was stopped. The local combat log is kept; the site cannot restart an abandoned upload.")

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
// tombstone precedes the request, so failure, restart and repeated clicks cannot
// restart the upload or create an abandon retry loop. No Storage DELETE occurs.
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
