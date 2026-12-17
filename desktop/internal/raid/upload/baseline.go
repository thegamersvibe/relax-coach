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
	r, err := c.fetchHashed(ctx, "/api/companion/baseline", etag, BaselineMaxBytes, ErrBaselineNotLinked, ErrBaselineRefused)
	return BaselineReply(r), err
}

// FetchMeleeBaseline is the optional W3 melee-cell download: its own route
// and its own bytes (baseline-melee.json), never the snapshot route, so an
// app that predates melee cells never sees them. Same rules as FetchBaseline.
func (c *Client) FetchMeleeBaseline(ctx context.Context, etag string) (BaselineReply, error) {
	r, err := c.fetchHashed(ctx, "/api/companion/baseline-melee", etag, BaselineMaxBytes, ErrBaselineNotLinked, ErrBaselineRefused)
	return BaselineReply(r), err
}

// fetchHashed is one optional device-linked GET of bytes the site names by
// their sha256 (the ETag), shared by the hosted baseline and the hosted raid
// rules: at most max bytes, Accept-Encoding identity, a weak tag only when it
// names the bytes, and no answer (a 401 included) that unlinks the app.
func (c *Client) fetchHashed(ctx context.Context, path, etag string, max int, notLinked, refused error, header ...string) (hashedReply, error) {
	c.mu.RLock()
	token := c.token
	c.mu.RUnlock()
	if token == "" {
		return hashedReply{}, notLinked
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return hashedReply{}, errors.New("invalid site request")
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Authorization", "Bearer "+token)
	// The exact bytes, never compressed: the ETag names them, and an edge
	// that compresses would weaken it (as the signed downloads do).
	req.Header.Set("Accept-Encoding", "identity")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	if baselineTagPattern.MatchString(etag) {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := c.api.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return hashedReply{}, ctx.Err()
		}
		return hashedReply{}, &Refusal{Code: "network"}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotModified:
		return hashedReply{NotModified: true, ETag: res.Header.Get("ETag")}, nil
	case http.StatusOK:
	default:
		media, _, mimeErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if mimeErr != nil || media != "application/json" {
			return hashedReply{}, &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
		}
		// This read is optional, so no answer to it unlinks the app: a 401 is
		// a refusal like any other (a site-side scope or route bug must not
		// unlink every member).
		err = decodeResponse(res, nil)
		if err == nil {
			err = &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
		}
		return hashedReply{}, err
	}
	media, _, mimeErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
	tag := res.Header.Get("ETag")
	if weakBaselineTagPattern.MatchString(tag) {
		tag = tag[len("W/"):]
	}
	if mimeErr != nil || media != "application/json" || !baselineTagPattern.MatchString(tag) {
		return hashedReply{}, refused
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, int64(max)+1))
	if err != nil {
		if ctx.Err() != nil {
			return hashedReply{}, ctx.Err()
		}
		return hashedReply{}, &Refusal{Code: "network"}
	}
	if len(body) > max {
		return hashedReply{}, refused
	}
	sum := sha256.Sum256(body)
	if tag != `"`+hex.EncodeToString(sum[:])+`"` {
		return hashedReply{}, refused
	}
	return hashedReply{Body: body, ETag: tag}, nil
}

// hashedReply is BaselineReply's shape for any hashed download.
type hashedReply struct {
	NotModified bool
	Body        []byte
	ETag        string
}
