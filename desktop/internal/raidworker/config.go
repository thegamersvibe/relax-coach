package raidworker

import (
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	SiteURL, TokenFile, StateDir, RulesDir, PackDir string
	Budget, RequestTimeout                          time.Duration
	MemoryBytes                                     int64 // zero uses the 512 MiB default
	MaxJobs                                         int
	DryRun                                          bool
	// ScoreMode is RAID_WORKER_SCORE_MODE: "off" (the default; "" reads as
	// off), "shadow" or "publish" (score_mode.go).
	ScoreMode string
}

func FromEnv(get func(string) string) (Config, error) {
	c := Config{SiteURL: get("RAID_WORKER_SITE_URL"), TokenFile: get("RAID_WORKER_TOKEN_FILE"), StateDir: get("RAID_WORKER_STATE_DIR"), RulesDir: get("RAID_WORKER_RULES_DIR"), PackDir: get("RAID_WORKER_PACK_DIR"), Budget: 15 * time.Minute, RequestTimeout: 55 * time.Second, MaxJobs: 20}
	for _, v := range []struct {
		name string
		dst  *time.Duration
	}{{"RAID_WORKER_BUDGET", &c.Budget}, {"RAID_WORKER_REQUEST_TIMEOUT", &c.RequestTimeout}} {
		if s := get(v.name); s != "" {
			d, e := time.ParseDuration(s)
			if e != nil || d <= 0 || d > 24*time.Hour {
				return c, ErrConfig
			}
			*v.dst = d
		}
	}
	if s := get("RAID_WORKER_MAX_JOBS"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 || n > 1000 {
			return c, ErrConfig
		}
		c.MaxJobs = n
	}
	c.ScoreMode = ScoreOff
	if s := get("RAID_WORKER_SCORE_MODE"); s != "" {
		c.ScoreMode = s
	}
	c.MemoryBytes = defaultMemoryBytes
	if s := get("RAID_WORKER_MEMORY_MIB"); s != "" {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 64 || n > 8192 {
			return c, ErrConfig
		}
		c.MemoryBytes = n << 20
	}
	return c, c.validate()
}
func safeURL(s string) bool {
	u, e := url.Parse(s)
	if e != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && ip != nil && ip.IsLoopback()
}
func (c Config) validate() error {
	if n := memoryBytes(c.MemoryBytes); n < 64<<20 || n > 8192<<20 {
		return ErrConfig
	}
	switch c.ScoreMode {
	case "", ScoreOff, ScoreShadow, ScorePublish:
	default:
		return ErrConfig
	}
	u, e := url.Parse(c.SiteURL)
	if e != nil || !safeURL(c.SiteURL) || u.RawQuery != "" || (u.Path != "" && u.Path != "/") || c.TokenFile == "" || c.StateDir == "" || c.Budget <= 0 || c.RequestTimeout <= 0 || c.MaxJobs < 1 {
		return ErrConfig
	}
	return nil
}
func readToken(path string) (string, error) {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", ErrConfig
	}
	f, e := os.Open(path)
	if e != nil {
		return "", ErrConfig
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(info, opened) {
		return "", ErrConfig
	}
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return "", ErrConfig
	}
	s := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if !tokenPattern.MatchString(s) {
		return "", ErrConfig
	}
	return s, nil
}
