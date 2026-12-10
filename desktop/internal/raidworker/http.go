package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

const workerBase = "/api/raid-logs/worker/"

type client struct {
	base, token string
	http        *http.Client
	timeout     time.Duration
}

func newClient(c Config, token string) *client {
	return &client{strings.TrimRight(c.SiteURL, "/"), token, &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, c.RequestTimeout}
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
		// server_scored is terminal for a publication, so it alone is read
		// strictly (errorCode) below.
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
		case "server_scored":
			// The contract lets only upload finish send it (callers treat
			// errServerScored as finish's answer); from any other call it
			// is a protocol error. It retires the journal entry, so only a
			// reply that is exactly one object with one string error
			// server_scored settles it; a duplicate, case-folded or wrong-typed
			// error, a status or rawHash beside it, or trailing data is a
			// protocol error and the entry is kept.
			if code, ok := errorCode(b); ok && code == "server_scored" && resp.StatusCode == http.StatusConflict && isFinishCall(path, body) {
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

// errorCode reads an error reply's code. A JSON object must have unique keys,
// no reserved key in another case (foldedReplyKey) and, when it has an error,
// a string one and no status or rawHash beside it (namesOutcome):
// encoding/json would take the last duplicate (or keep an earlier string past
// a later number), and finish's server_scored retires a publication
// (merge.go, worker.go). Such a reply is not ok. A body that is not a JSON
// object (a proxy's page) names no code.
func errorCode(b []byte) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || fields == nil {
		return "", true
	}
	if strictObject(b, &fields) != nil || foldedReplyKey(fields) {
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
// rawHash, in any case. Such a reply ({"error":"server_scored","status":
// "complete"}) contradicts itself, so it never retires or settles a
// publication.
func namesOutcome(fields map[string]json.RawMessage) bool {
	for key := range fields {
		if strings.EqualFold(key, "status") || strings.EqualFold(key, "rawHash") {
			return true
		}
	}
	return false
}

// strictObject decodes one JSON object with unique keys and nothing after it.
func strictObject(raw []byte, out *map[string]json.RawMessage) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return ErrProtocol
	}
	m := map[string]json.RawMessage{}
	for d.More() {
		t, e = d.Token()
		key, ok := t.(string)
		if e != nil || !ok {
			return ErrProtocol
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return ErrProtocol
		}
		if _, dup := m[key]; dup {
			return ErrProtocol
		}
		m[key] = v
	}
	if t, e = d.Token(); e != nil || t != json.Delim('}') {
		return ErrProtocol
	}
	if _, e = d.Token(); e != io.EOF {
		return ErrProtocol
	}
	*out = m
	return nil
}

// replyKeys are the keys a deciding reply (finish's complete, an error code)
// is read by.
var replyKeys = [...]string{"status", "rawHash", "error"}

// foldedReplyKey reports whether fields names a reply key in another case
// ("Status", "ERROR", "rawhash"), beside the exact key or instead of it. Such a
// key is a second spelling a case-insensitive reader would take, so the reply
// is ambiguous and decides nothing.
func foldedReplyKey(fields map[string]json.RawMessage) bool {
	for key := range fields {
		for _, reserved := range replyKeys {
			if key != reserved && strings.EqualFold(key, reserved) {
				return true
			}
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

// isFinishCall reports an upload finish control call.
func isFinishCall(path string, body any) bool {
	m, ok := body.(map[string]any)
	return ok && path == "upload" && m["action"] == "finish"
}
