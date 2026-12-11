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
	if resp.StatusCode == 403 && isFinish(path, body) {
		// Only the RPC's own refusal, error exactly "forbidden" (the row is
		// another worker token's) and no status or rawHash beside it,
		// concerns the publication. Any other 403 on this route (wrong_scope,
		// an empty, malformed or contradictory body) refuses the token
		// itself and stops the run below.
		b, e := io.ReadAll(io.LimitReader(resp.Body, maxControlReplyBytes+1))
		if e == nil && int64(len(b)) <= maxControlReplyBytes {
			if code, ok := errorCode(b); ok && code == "forbidden" {
				return errFinishForbidden
			}
		}
		return ErrAuth
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return ErrAuth
	}
	// A 5xx or 429 is a retry whatever its body says or however long it is
	// (a proxy or an overloaded site), never a protocol fault: no error code
	// changes it, so the body is not read.
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return ErrRetry
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, maxControlReplyBytes+1))
	if e != nil {
		return ErrTransfer
	}
	if int64(len(b)) > maxControlReplyBytes {
		return ErrProtocol
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		code, ok := errorCode(b)
		if !ok {
			return ErrProtocol // strict refusal: 2xx/4xx replies only reach here
		}
		switch code {
		case "not_found":
			if resp.StatusCode == http.StatusNotFound {
				return errNotFound
			}
		case "upload_conflict":
			if resp.StatusCode == http.StatusConflict {
				return errUploadConflict
			}
		case "server_scored":
			// The contract lets only upload finish send it (callers treat
			// errServerScored as finish's answer); from any other call it
			// is a protocol error. It retires the journal entry, so only a
			// reply that is exactly one object with one string error
			// server_scored settles it (errorCode above: a duplicate,
			// case-folded or wrong-typed error, a status or rawHash beside
			// it, or trailing data is a protocol error and the entry is kept).
			if resp.StatusCode == http.StatusConflict && isFinish(path, body) {
				return errServerScored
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
		return ErrProtocol
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		return ErrProtocol
	}
	return nil
}

// errorCode reads an error reply's code. A JSON object must have unique keys,
// no reserved key in another case (foldedReplyKey) and, when it has an error,
// a string one and no status or rawHash beside it (namesOutcome):
// encoding/json would take the last duplicate (or keep an earlier string past
// a later number), and finish's not_found and forbidden decide a publication
// and its server_scored retires one (merge.go, worker.go). Such a reply is not ok. A body that is not a JSON
// object (a proxy's page) names no code.
func errorCode(b []byte) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || fields == nil {
		return "", true
	}
	if strictObject(b, &fields) != nil || foldedReplyKey(fields, replyKeys[:]) {
		return "", false
	}
	raw, has := fields["error"]
	var code string
	if has && (len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &code) != nil) {
		return "", false
	}
	if has && namesOutcome(fields) {
		return "", false
	}
	return code, true
}

// namesOutcome reports whether an error reply also carries status or
// rawHash, in any case. Such a reply ({"error":"not_found","status":
// "complete"}) contradicts itself: it is no not_found (the 404 path refuses it
// as site_protocol_invalid), no forbidden (a finish 403 then takes the
// credential path) and no server_scored ({"error":"server_scored","status":
// "complete"} is a protocol error), so it never retires or settles a
// publication.
func namesOutcome(fields map[string]json.RawMessage) bool {
	for key := range fields {
		if strings.EqualFold(key, "status") || strings.EqualFold(key, "rawHash") {
			return true
		}
	}
	return false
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

// replyKeys are the keys a deciding reply (finish's complete, restart's
// restarted, an error code) is read by.
var replyKeys = [...]string{"status", "rawHash", "error"}

// startReplyKeys are the keys a 2xx start reply is read by: Started's json
// tags and error.
var startReplyKeys = [...]string{"status", "rawHash", "error", "uploads", "packUploads", "nightUpload"}

// foldedReplyKey reports whether fields names one of keys in another case
// ("Status", "ERROR", "rawhash"), beside the exact key or instead of it. Such a
// key is a second spelling a case-insensitive reader would take, so the reply
// is ambiguous and decides nothing.
func foldedReplyKey(fields map[string]json.RawMessage, keys []string) bool {
	for key := range fields {
		for _, reserved := range keys {
			if key != reserved && strings.EqualFold(key, reserved) {
				return true
			}
		}
	}
	return false
}

// isFinish reports an upload finish control call, the one call whose 403
// names a row owned by another worker token rather than refused credentials.
func isFinish(path string, body any) bool {
	m, ok := body.(map[string]any)
	return ok && path == "upload" && m["action"] == "finish"
}
