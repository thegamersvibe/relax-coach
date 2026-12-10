package raidworker

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
)

// configIdentity is the identity of the score config this run builds nights
// under: the rules and baseline actually applied (the score_config note), each
// hosted document with its revision or version and its sha256, e.g.
// "rules=hosted:7@<sha256>;baseline=hosted:2026-01-02.1@<sha256>", or
// "rules=built_in;baseline=rules_dir". A refused document is not applied and
// does not appear. The built-in files ship with the binary, so Version covers
// them.
//
// A pending publication records it (publication.Config). On resume, an entry
// whose Engine or Config differs from this run's would rebuild different
// bytes against the old reservation, so it is restarted or dropped (D1).
func (c *client) configIdentity(ctx context.Context, conf Config, st *state, s *Summary) (string, error) {
	if c.configID != "" {
		return c.configID, nil
	}
	if _, e := c.scoreRules(ctx, conf, st, s); e != nil {
		return "", e
	}
	note := s.ScoreConfig
	if note == nil {
		return "", ErrLocal // scoreRules succeeded without its note
	}
	dir := filepath.Join(st.dir, scoreConfigDir)
	rules := "rules=" + note.Rules
	if r, ok := strings.CutPrefix(note.Rules, "hosted:"); ok {
		d := readConfigCache(dir, rulesCacheName, true)
		if d == nil || strconv.FormatInt(d.Revision, 10) != r {
			return "", ErrLocal // the applied document is the cached one
		}
		rules += "@" + d.SHA256
	}
	baseline := "baseline=" + note.Baseline
	if v, ok := strings.CutPrefix(note.Baseline, "hosted:"); ok {
		d := readConfigCache(dir, baselineCacheName, false)
		if d == nil || d.Version != v {
			return "", ErrLocal
		}
		baseline += "@" + d.SHA256
	}
	c.configID = rules + ";" + baseline
	return c.configID, nil
}

// sameBuild reports whether entry was journaled by this build under this
// run's score config. An entry without either field predates it: different.
func sameBuild(entry publication, config string) bool {
	return entry.Engine != "" && entry.Engine == Version && entry.Config != "" && entry.Config == config
}
