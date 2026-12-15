package upload

import (
	"context"
	"errors"
)

// RaidRulesMaxBytes is the site's own limit for a stored raid rules document
// (RAID_RULES_MAX_BYTES).
var RaidRulesMaxBytes = limits.RaidRules

// ErrRaidRulesNotLinked: no device link, so no request was made.
var ErrRaidRulesNotLinked = errors.New("not linked; no hosted raid rules request")

// ErrRaidRulesRefused: the site answered 200 but the bytes are unusable (too
// large, not JSON, or not the bytes its ETag names). Never a reason to touch
// the cache.
var ErrRaidRulesRefused = errors.New("hosted raid rules download refused")

// RaidRulesReaderHeader names, on every rules request (the app's and the
// score worker's), which optional sections this reader applies. The site
// serves the officers' avoidable section only to a request that names
// RaidRulesReader; an older app or worker, which would refuse the whole
// document for it, is served the document without it.
const (
	RaidRulesReaderHeader = "X-Raid-Rules-Reader"
	RaidRulesReader       = "avoidable-1"
)

// RaidRulesReply is one answer to GET /api/companion/raid-rules.
type RaidRulesReply struct {
	NotModified bool   // 304 for the tag that was sent
	NoRules     bool   // 404 no_rules: officers have saved no rules yet
	Body        []byte // the exact served bytes (200 only)
	ETag        string // the strong quoted sha256 of Body
}

// FetchRaidRules reads the officers' newest saved raid rules through the
// device link, once, exactly as FetchBaseline reads the snapshot. A 404 whose
// JSON error is no_rules is the site saying nothing is saved yet (NoRules);
// every other answer that is not 200 or 304 is a *Refusal, and none unlinks.
func (c *Client) FetchRaidRules(ctx context.Context, etag string) (RaidRulesReply, error) {
	r, err := c.fetchHashed(ctx, "/api/companion/raid-rules", etag, RaidRulesMaxBytes, ErrRaidRulesNotLinked, ErrRaidRulesRefused, RaidRulesReaderHeader, RaidRulesReader)
	var refusal *Refusal
	if errors.As(err, &refusal) && refusal.Status == 404 && refusal.Code == "no_rules" {
		return RaidRulesReply{NoRules: true}, nil
	}
	return RaidRulesReply{NotModified: r.NotModified, Body: r.Body, ETag: r.ETag}, err
}
