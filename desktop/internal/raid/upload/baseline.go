package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
)

// BaselineMaxBytes is the site's own limit for a stored snapshot.
var BaselineMaxBytes = limits.Baseline

// ErrBaselineNotLinked: no device link, so no request was made.
var ErrBaselineNotLinked = errors.New("not linked; no hosted baseline request")

// ErrBaselineRefused: the site answered 200 but the bytes are unusable (too large,
// not JSON, or not the bytes its ETag names). Never a reason to touch the cache.
var ErrBaselineRefused = errors.New("hosted baseline download refused")

// The site's ETag is the quoted lower-case hex sha256 of the served bytes.
var baselineTagPattern = regexp.MustCompile(`^"[0-9a-f]{64}"$`)

// An edge that compresses may weaken it to W/"<sha256>"; the hash inside must
// still be the sha256 of the bytes.
var weakBaselineTagPattern = regexp.MustCompile(`^W/"[0-9a-f]{64}"$`)

// BaselineReply is one answer to GET /api/companion/baseline.
type BaselineReply struct {
	NotModified bool   // 304 for the tag that was sent
	Body        []byte // the exact served bytes (200 only)
	ETag        string // the strong quoted sha256 of Body (a weak tag is returned strong)
}

// FetchBaseline reads the site's newest foreverlogs snapshot through the device
// link, once (no retry: it runs at start-up under the caller's deadline). etag
// is sent as If-None-Match only when it is a well-formed strong sha256 tag.
// Errors carry codes only, never the token or the request URL.
func (c *Client) FetchBaseline(ctx context.Context, etag string) (BaselineReply, error) {
	c.mu.RLock()
	token := c.token
	c.mu.RUnlock()
	if token == "" {
		return BaselineReply{}, ErrBaselineNotLinked
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/companion/baseline", nil)
	if err != nil {
		return BaselineReply{}, errors.New("invalid site request")
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Authorization", "Bearer "+token)
	// The exact bytes, never compressed: the ETag names them, and an edge
	// that compresses would weaken it (as the signed downloads do).
	req.Header.Set("Accept-Encoding", "identity")
	if baselineTagPattern.MatchString(etag) {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := c.api.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return BaselineReply{}, ctx.Err()
		}
		return BaselineReply{}, &Refusal{Code: "network"}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotModified:
		return BaselineReply{NotModified: true, ETag: res.Header.Get("ETag")}, nil
	case http.StatusOK:
	default:
		media, _, mimeErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if mimeErr != nil || media != "application/json" {
			return BaselineReply{}, &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
		}
		// This read is optional, so no answer to it unlinks the app: a 401 is
		// a refusal like any other (a site-side scope or route bug must not
		// unlink every member).
		err = decodeResponse(res, nil)
		if err == nil {
			err = &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
		}
		return BaselineReply{}, err
	}
	media, _, mimeErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
	tag := res.Header.Get("ETag")
	if weakBaselineTagPattern.MatchString(tag) {
		tag = tag[len("W/"):]
	}
	if mimeErr != nil || media != "application/json" || !baselineTagPattern.MatchString(tag) {
		return BaselineReply{}, ErrBaselineRefused
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, int64(BaselineMaxBytes)+1))
	if err != nil {
		if ctx.Err() != nil {
			return BaselineReply{}, ctx.Err()
		}
		return BaselineReply{}, &Refusal{Code: "network"}
	}
	if len(body) > BaselineMaxBytes {
		return BaselineReply{}, ErrBaselineRefused
	}
	sum := sha256.Sum256(body)
	if tag != `"`+hex.EncodeToString(sum[:])+`"` {
		return BaselineReply{}, ErrBaselineRefused
	}
	return BaselineReply{Body: body, ETag: tag}, nil
}
