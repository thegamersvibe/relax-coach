package raidworker

import (
	"context"
	"encoding/json"
	"io"
)

type Summary struct {
	DryRun     bool `json:"dry_run"`
	Verified   int  `json:"verified"`
	Mismatched int  `json:"mismatched"`
	Merged     int  `json:"merged"`
	Deferred   int  `json:"deferred"`
}

func Run(ctx context.Context, c Config, out io.Writer) (s Summary, err error) {
	defer func() { _ = json.NewEncoder(out).Encode(s) }()
	if e := c.validate(); e != nil {
		return s, e
	}
	if c.DryRun {
		s.DryRun = true
		return s, nil
	}
	token, e := readToken(c.TokenFile)
	if e != nil {
		return s, e
	}
	ctx, cancel := context.WithTimeout(ctx, c.Budget)
	defer cancel()
	cl := newClient(c, token)
	if e = cl.call(ctx, "ping", nil, nil); e != nil {
		return s, e
	}
	after := ""
	jobs := 0
	for {
		body := map[string]any{"action": "verify_jobs"}
		if after != "" {
			body["after"] = after
		}
		var page struct {
			Jobs []Job   `json:"jobs"`
			Next *string `json:"next"`
		}
		if e = cl.call(ctx, "upload", body, &page); e != nil {
			return s, e
		}
		if len(page.Jobs) > 100 {
			return s, ErrProtocol
		}
		for _, j := range page.Jobs {
			if jobs >= c.MaxJobs {
				return s, nil
			}
			jobs++
			bad, e := cl.verify(ctx, j)
			if e != nil {
				return s, e
			}
			if bad {
				s.Mismatched++
			} else {
				s.Verified++
			}
		}
		if page.Next == nil {
			break
		}
		if *page.Next <= after {
			return s, ErrProtocol
		}
		after = *page.Next
	}
	var waiting struct {
		Nights []string `json:"nights"`
		Next   *string  `json:"next"`
	}
	if e = cl.call(ctx, "waiting", nil, &waiting); e != nil {
		return s, e
	}
	s.Deferred = len(waiting.Nights)
	return s, nil
}
