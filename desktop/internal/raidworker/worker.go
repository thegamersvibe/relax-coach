package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"runtime/debug"
	"sort"
)

type Summary struct {
	SourceLimited int      `json:"source_limit,omitempty"`
	Fallbacks     int      `json:"fallbacks,omitempty"`
	Plan          []string `json:"plan,omitempty"`
	DryRun        bool     `json:"dry_run"`
	Verified      int      `json:"verified"`
	Mismatched    int      `json:"mismatched"`
	Merged        int      `json:"merged"`
	Deferred      int      `json:"deferred"`
	Dropped       int      `json:"dropped"`
}

func Run(ctx context.Context, c Config, out io.Writer) (s Summary, err error) {
	defer func() { _ = json.NewEncoder(out).Encode(s) }()
	if e := c.validate(); e != nil {
		return s, e
	}
	if c.DryRun {
		s.DryRun = true
		s.Plan = []string{"authenticate worker", "verify queued whole files", "resume pending publications", "select initial references or compose best complete boss fights over required baselines"}
		return s, nil
	}
	token, e := readToken(c.TokenFile)
	if e != nil {
		return s, e
	}
	st, e := openState(c.StateDir)
	if e != nil {
		return s, e
	}
	unlock, e := lockState(c.StateDir)
	if e != nil {
		return s, e
	}
	defer unlock()
	st, e = openState(c.StateDir) // reread only after exclusive admission
	if e != nil {
		return s, e
	}
	if e = st.clean(); e != nil {
		return s, e
	}
	ctx, cancel := context.WithTimeout(ctx, c.Budget)
	defer cancel()
	ctx, mem := withMemory(ctx, c.MemoryBytes)
	previousLimit := debug.SetMemoryLimit(memoryBytes(c.MemoryBytes) * 3 / 4)
	defer debug.SetMemoryLimit(previousLimit)
	if e = mem.check(0); e != nil {
		return s, e
	}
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
	// Settlement can outlive queue eligibility, so retry our own durable hashes.
	hashes := []string{}
	for h := range st.pending {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)
	for _, h := range hashes {
		if jobs >= c.MaxJobs {
			return s, nil
		}
		jobs++
		if e = cl.finish(ctx, h); e == nil {
			delete(st.pending, h)
			if e = st.save(); e != nil {
				return s, e
			}
			s.Merged++
		} else if e == ErrAuth {
			return s, e
		}
	}
	after = ""
	for {
		path := "waiting"
		if after != "" {
			path += "?after=" + url.QueryEscape(after)
		}
		var waiting struct {
			Nights []string `json:"nights"`
			Next   *string  `json:"next"`
		}
		if e = cl.call(ctx, path, nil, &waiting); e != nil {
			return s, e
		}
		if len(waiting.Nights) > 100 {
			return s, ErrProtocol
		}
		for _, id := range waiting.Nights {
			if jobs >= c.MaxJobs {
				s.Deferred++
				return s, nil
			}
			jobs++
			if e = cl.mergeReference(ctx, c, st, id, &s); e != nil {
				if e == ErrSourceLimit {
					s.SourceLimited++
					continue
				}
				s.Deferred++
				return s, e
			}
		}
		if waiting.Next == nil {
			break
		}
		if *waiting.Next <= after || !validHash(*waiting.Next) {
			return s, ErrProtocol
		}
		after = *waiting.Next
	}
	if len(st.pending) > 0 {
		s.Deferred += len(st.pending)
		return s, ErrRetry
	}
	return s, nil
}
