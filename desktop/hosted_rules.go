package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

type hostedRulesSource interface {
	Linked() bool
	FetchRaidRules(context.Context, string) (upload.RaidRulesReply, error)
}

// startupRulesStatus names a refused start-up download ("raid rules revision
// N refused"; "" for none). The status line and the raid page add the rules
// that score instead (rulesRefusedLine).
var startupRulesStatus string

// startHostedRulesRefresh asks the site for the officers' raid rules in the
// background, beside the baseline read, under the same 5 s limit; the
// returned wait is called before raid rules load. It never fails start.
func startHostedRulesRefresh() (wait func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := defaultGuildClient()
		if err != nil {
			return
		}
		dir, err := raidrules.HostedRulesDir()
		if err != nil {
			return
		}
		startupRulesStatus = refreshHostedRules(context.Background(), c, dir, hostedBaselineTimeout)
	}()
	return func() { <-done }
}

// refreshHostedRules asks the site for the officers' saved raid rules once,
// within timeout, and keeps them only if this app's loader accepts them laid
// over the built-in files. 404 no_rules (nothing saved yet) removes the cache,
// or marks it withdrawn when it cannot be removed: the built-in files score,
// never a default, until a new document is stored. Every other answer (not linked,
// offline, timeout, 304, 401/403/5xx, refusal) keeps the cache as it is. The
// return value is the status line, set only for a refused download.
func refreshHostedRules(ctx context.Context, src hostedRulesSource, dir string, timeout time.Duration) string {
	if src == nil || !src.Linked() {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	reply, err := src.FetchRaidRules(ctx, raidrules.HostedRulesETag(dir))
	switch {
	case errors.Is(err, upload.ErrRaidRulesRefused):
		return refusedRules(dir, nil)
	case err != nil:
		log.Printf("hosted raid rules: %s (%s)", keptOrBuiltIn(dir), baselineFailure(err))
		return ""
	case reply.NoRules:
		if err := raidrules.ClearHostedRules(dir); err != nil {
			log.Print("hosted raid rules: none saved on the site; could not remove the cached copy, it is withdrawn; the built-in rules score")
			return ""
		}
		log.Print("hosted raid rules: none saved on the site; the built-in rules score")
		return ""
	case reply.NotModified:
		return ""
	}
	if _, err = storeHostedRules(dir, reply.Body); err != nil {
		if errors.Is(err, raidrules.ErrHostedRulesRefused) {
			return refusedRules(dir, reply.Body)
		}
		if errors.Is(err, raidrules.ErrWithdrawalNotLifted) {
			log.Print("hosted raid rules: saved the download, but the site's earlier withdrawal could not be lifted; the built-in rules score")
			return ""
		}
		log.Print("hosted raid rules: could not save the download; " + keptOrBuiltIn(dir))
	}
	return ""
}

// keptOrBuiltIn says which rules score after a refresh that changed nothing:
// the cached copy, or (when no cached copy scores) the built-in rules.
func keptOrBuiltIn(dir string) string {
	if raidrules.HostedRulesInUse(dir) {
		return "kept the cached copy"
	}
	return "no cached copy is used; the built-in rules score"
}

// storeHostedRules is raidrules.StoreHostedRules (a test seam).
var storeHostedRules = raidrules.StoreHostedRules

// A revision the status line may show: a positive integer of at most 16 digits
// that the site's reader could accept (1 to 2^53-1).
var rulesRevisionShape = regexp.MustCompile(`^[1-9][0-9]{0,15}$`)

// refusedRules is the one status line for a download that is not kept; the
// log says which rules score (keptOrBuiltIn).
func refusedRules(dir string, body []byte) string {
	revision := "(unknown revision)"
	var v struct {
		Revision json.RawMessage `json:"revision"`
	}
	if json.Unmarshal(body, &v) == nil && rulesRevisionShape.Match(v.Revision) {
		if n, err := strconv.ParseInt(string(v.Revision), 10, 64); err == nil && n <= 1<<53-1 {
			revision = "revision " + string(v.Revision)
		}
	}
	line := "raid rules " + revision + " refused"
	log.Print("hosted " + line + "; " + keptOrBuiltIn(dir))
	return line
}

// rulesRefusedLine says which rules score after a refused download: refused
// ("raid rules revision N refused") and then the source of the config that
// scores, i.e. the cached revision this app loaded or the built-in rules.
// "" when nothing was refused.
func rulesRefusedLine(refused string, using cfg.RulesSource) string {
	if refused == "" {
		return ""
	}
	if using.Hosted {
		return refused + "; using revision " + strconv.FormatInt(using.Revision, 10)
	}
	return refused + "; using the built-in rules"
}

// pageRulesLine is the refusal line as the raid page shows it: the same
// wording as the status line, starting with a capital letter.
func pageRulesLine(line string) string {
	if line == "" {
		return ""
	}
	return strings.ToUpper(line[:1]) + line[1:]
}

// startupStatusLine is the start-up status line: the baseline's and the raid
// rules' lines, joined. using is the source of the loaded raid config.
func startupStatusLine(using cfg.RulesSource) string {
	var lines []string
	for _, line := range []string{startupBaselineStatus, rulesRefusedLine(startupRulesStatus, using)} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "; ")
}
