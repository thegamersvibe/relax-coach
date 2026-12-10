package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

const workerBase = "/api/raid-logs/worker/"

type client struct {
	base, token string
	http        *http.Client
	timeout     time.Duration
	// The run's one score_config read (scoreRules), made on first use.
	configRead bool
	config     *cfg.Config
	configErr  error
	// configID is the run's configIdentity, computed on first use.
	configID string
}

func newClient(c Config, token string) *client {
	return &client{base: strings.TrimRight(c.SiteURL, "/"), token: token, http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, timeout: c.RequestTimeout}
}
func (c *client) call(ctx context.Context, path string, body any, out any) error {
	method := "GET"
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil || len(b) > 256<<10 {
			return ErrProtocol
		}
		reader = bytes.NewReader(b)
		method = "POST"
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	r, e := http.NewRequestWithContext(ctx, method, c.base+workerBase+path, reader)
	if e != nil {
		return ErrProtocol
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", "application/json")
	resp, e := c.http.Do(r)
	if e != nil {
		return ErrTransfer
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return ErrAuth
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, maxControlReplyBytes+1))
	if e != nil {
		return ErrTransfer
	}
	if int64(len(b)) > maxControlReplyBytes {
		return ErrProtocol
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var v struct {
			Error string `json:"error"`
		}
		// The trusted site emits a single string error. encoding/json accepts
		// duplicate keys (including a partially decoded error on malformed JSON);
		// this inherited 404 behavior is documented, not hardened in this change.
		_ = json.Unmarshal(b, &v)
		switch v.Error {
		case "not_found":
			if resp.StatusCode == http.StatusNotFound {
				return errNotFound
			}
		case "upload_conflict":
			if resp.StatusCode == http.StatusConflict {
				return errUploadConflict
			}
		case "source_limit":
			if resp.StatusCode == http.StatusConflict {
				return ErrSourceLimit
			}
		case "raw_hash_mismatch":
			if resp.StatusCode == 400 || resp.StatusCode == 409 {
				return ErrMismatch
			}
		case "sources_changed":
			if resp.StatusCode == http.StatusConflict {
				return ErrChanged
			}
		case "parts_pending", "object_missing":
			if resp.StatusCode == http.StatusConflict {
				return errPartsPending
			}
		case "try_again", "not_ready":
			return ErrRetry
		case "invalid_action":
			if resp.StatusCode == http.StatusBadRequest {
				return errInvalidAction
			}
		}
		if resp.StatusCode >= 500 || resp.StatusCode == 429 {
			return ErrRetry
		}
		return ErrProtocol
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		return ErrProtocol
	}
	return nil
}
func (c *client) download(ctx context.Context, d Download) (io.ReadCloser, error) {
	if !safeURL(d.SignedURL) {
		return nil, ErrProtocol
	}
	r, e := http.NewRequestWithContext(ctx, "GET", d.SignedURL, nil)
	if e != nil {
		return nil, ErrProtocol
	}
	r.Header.Set("Accept-Encoding", "identity")
	resp, e := c.http.Do(r)
	if e != nil {
		return nil, ErrTransfer
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, ErrTransfer
	}
	return resp.Body, nil
}
