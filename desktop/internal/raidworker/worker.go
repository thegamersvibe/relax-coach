package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"runtime/debug"
	"sort"
	"time"
)

// Three unfinished reconciliation runs trigger the explicit overdue marker.
const pendingWarningRuns = 3

type PendingIssue struct {
	RawHash string `json:"rawHash"`
	NightID string `json:"nightId,omitempty"`
	Runs    int    `json:"runs"`
	Overdue bool   `json:"overdue"`
}

type RetiredPublication struct {
	RawHash string `json:"rawHash"`
	Reason  string `json:"reason"`
}

type VerifyFailure struct {
	RawHash string `json:"rawHash,omitempty"`
	Source  string `json:"source,omitempty"`
	Reason  string `json:"reason"`
}

type Summary struct {
	VerifyFailures []VerifyFailure      `json:"verifyFailures,omitempty"`
	Retired        []RetiredPublication `json:"retired,omitempty"`
	Failures       []NightFailure       `json:"failures,omitempty"`
	DroppedSources []DroppedSource      `json:"droppedSources,omitempty"`
	PackNotes      []PackNote           `json:"packNotes,omitempty"`
	Pending        []PendingIssue       `json:"pending,omitempty"`
	SourceLimited  int                  `json:"source_limit,omitempty"`
	Fallbacks      int                  `json:"fallbacks,omitempty"`
	// Restarted counts resumed publications released and started afresh
	// because another build or score config journaled them (D1).
	Restarted   int           `json:"restarted,omitempty"`
	Plan        []string      `json:"plan,omitempty"`
	ScoreConfig *ScoreConfig  `json:"score_config,omitempty"`
	Score       *ScoreSummary `json:"score,omitempty"`
	DryRun      bool          `json:"dry_run"`
	Verified    int           `json:"verified"`
	Mismatched  int           `json:"mismatched"`
	Merged      int           `json:"merged"`
	Deferred    int           `json:"deferred"`
	Dropped     int           `json:"dropped"`
}

func Run(ctx context.Context, c Config, out io.Writer) (s Summary, err error) {
	defer func() { _ = json.NewEncoder(out).Encode(s) }()
	if e := c.validate(); e != nil {
		return s, e
	}
	if c.DryRun {
		s.DryRun = true
		s.Plan = []string{"authenticate worker", "verify queued whole files", "resume pending publications", "select initial references or compose best complete boss fights over required baselines"}
		if c.ScoreMode == ScoreShadow || c.ScoreMode == ScorePublish {
			s.Plan = append(s.Plan, "lease score jobs and score them ("+c.ScoreMode+")")
		}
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
	defer func() {
		for h, entry := range st.pending {
			s.Pending = append(s.Pending, PendingIssue{h, entry.NightID, entry.Runs, entry.Runs >= pendingWarningRuns})
		}
		sort.Slice(s.Pending, func(i, j int) bool { return s.Pending[i].RawHash < s.Pending[j].RawHash })
		if len(st.pending) > 0 {
			s.Deferred += len(st.pending)
			if err == nil {
				err = ErrRetry
			}
		}
	}()
	for h, entry := range st.pending {
		// Saturate before overflow, retaining a loud age rather than wrapping.
		if entry.Runs < 1_000_000 {
			entry.Runs++
		}
		st.pending[h] = entry
	}
	if len(st.pending) > 0 {
		if e = st.save(); e != nil {
			return s, e
		}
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
	var runErr error
	recordFailure := func(id string, cause error) error {
		if !validHash(id) {
			return ErrProtocol
		}
		if journaled, ok := journalCause(ctx, cause); ok {
			f, e := st.failNight(id, journaled, s.DroppedSources)
			if e != nil {
				return e
			}
			s.Failures = append(s.Failures, f)
			cause = journaled
		}
		if runErr == nil {
			runErr = cause
		}
		return nil
	}
	attempted := map[string]bool{}
	// Finish is the public contract's reconciliation operation (no status or
	// lease route exists). Unknown/terminal entries spend no job slots. A live
	// incomplete start is rebuilt with fresh capabilities as ONE job, even if
	// waiting no longer offers its night. Control-only settlement is exempt.
	hashes := []string{}
	for h := range st.pending {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)
	for _, h := range hashes {
		entry := st.pending[h]
		e = cl.finish(ctx, h)
		// An entry whose start the site never acknowledged (a lost start
		// reply, a 409 whose reply was lost or whose originals read failed):
		// complete answers for the raw hash, so it may be this token's
		// earlier version of the same bytes, not this publication. It is
		// neither merged nor cleared: the night is rebuilt as one job like
		// parts_pending (same slot and backoff), and its start
		// re-establishes the identity (an accepted reply settles it; a 409
		// is classified as on the first try).
		unacked := e == nil && entry.StartUnacked
		if unacked {
			e = errStartUnacked
		}
		// An entry kept by a collision (a 409 whose matching original is a
		// baseline, merge.go; also written by earlier builds that never asked
		// finish there): finish answers complete only for this token's own
		// row, so complete is this token's earlier version of the same bytes,
		// never this intent's publication. It is not merged: the entry
		// retires as worker_version_kept and the night is held, like the 409
		// path does when it first meets the baseline.
		if e == nil && entry.ConflictReason == collisionBaselineMatch {
			if re := st.retireKept(&s, h, entry.NightID, errWorkerVersionKept); re != errWorkerVersionKept {
				return s, re
			}
			continue
		}
		// Any other reason is one this build does not know (a later
		// build's): complete authorizes nothing for it. The entry stays
		// pending, not retired and not merged, and the night is reported as
		// upload_conflict; waiting does not rebuild it in this run.
		if e == nil && entry.ConflictReason != "" {
			if entry.NightID == "" {
				if runErr == nil {
					runErr = errUploadConflict
				}
				continue
			}
			attempted[entry.NightID] = true
			if ce := recordFailure(entry.NightID, errUploadConflict); ce != nil {
				return s, ce
			}
			continue
		}
		if e == nil {
			s.Merged++
		}
		// An entry flagged by an earlier build (a 409 met an original with
		// these bytes, then not_found): not_found proves nothing here and the
		// original cannot be re-checked without the rebuild, so rebuild it
		// like parts_pending. The rebuild's 409 path settles it.
		conflict := e == errNotFound && entry.Conflict
		if conflict {
			e = errUploadConflict
		}
		resumed := false
		if (e == errPartsPending || conflict || unacked) && entry.NightID != "" {
			f, failed := st.failures[entry.NightID]
			// Allow the first reconciliation to recover a lost start reply.
			// Repeated failed rebuilds honor backoff and yield the job slot.
			if failed && entry.Runs > 1 && f.coolingDown(time.Now()) {
				s.Failures = append(s.Failures, f)
				attempted[entry.NightID] = true
				if runErr == nil {
					runErr = ErrRetry
				}
			} else if jobs < c.MaxJobs {
				jobs++
				resumed = true
				attempted[entry.NightID] = true
				// Only parts_pending (409 object_missing maps to it too,
				// http.go) is evidence of an incomplete row of ours, the one
				// case a changed identity restarts (merge.go).
				e = cl.mergePublication(ctx, c, st, entry.NightID, &s, h, e == errPartsPending)
			}
		}
		if e == errAppVersionKept || e == errWorkerVersionKept {
			// Settled by the rebuild: entry retired and reported, night
			// marked. Neither a failure nor merged.
			continue
		}
		// server_scored is the site's definitive refusal for the night,
		// whatever the entry's StartUnacked or ConflictReason (those checks
		// above only read a complete or not_found). A rebuild retired,
		// reported and held it in mergePublication. A finish here retires
		// the entry below (never merged), holds its night, and remembers the
		// hash so a rebuild in this run sends neither start nor finish.
		if e == errServerScored {
			if resumed {
				continue
			}
			if validHash(entry.NightID) {
				if ce := st.holdServerScored(entry.NightID); ce != nil {
					return s, ce
				}
			}
			if st.scored == nil {
				st.scored = map[string]bool{}
			}
			st.scored[h] = true
		}
		if e == ErrAuth || e == ErrLocal {
			return s, e
		}
		if e == nil {
			if ce := st.clearFailure(entry.NightID); ce != nil {
				return s, ce
			}
		} else if resumed && e != ErrSourceLimit && e != errPublicationStale {
			if ce := recordFailure(entry.NightID, e); ce != nil {
				return s, ce
			}
		}
		if e == nil || e == errNotFound || e == errFinishForbidden || e == ErrMismatch || e == ErrChanged || e == ErrSourceLimit || e == errServerScored || e == errPublicationStale {
			if e != nil {
				s.Retired = append(s.Retired, RetiredPublication{h, e.Error()})
			}
			delete(st.pending, h)
			if e = st.save(); e != nil {
				return s, e
			}
		}
	}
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
				return s, runErr
			}
			jobs++
			bad, e := cl.verify(ctx, j)
			if e != nil {
				if e == ErrAuth || e == ErrLocal {
					return s, e
				}
				if ctx.Err() != nil {
					return s, ErrBudget
				}
				failure := VerifyFailure{Reason: ErrRetry.Error()}
				if validFailureReason(e.Error()) {
					failure.Reason = e.Error()
				}
				if validHash(j.RawHash) {
					failure.RawHash = j.RawHash
				}
				if j.Source == "single" || j.Source == "merged" {
					failure.Source = j.Source
				}
				s.VerifyFailures = append(s.VerifyFailures, failure)
				s.Deferred++
				if runErr == nil {
					runErr = e
				}
				continue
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
	after = ""
	// Absence is authoritative only after every waiting page was read. Track
	// existing failures, not an unbounded set of historical candidate IDs.
	unseen := map[string]bool{}
	for id := range st.failures {
		unseen[id] = true
	}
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
			if !validHash(id) {
				return s, ErrProtocol
			}
			delete(unseen, id)
			if attempted[id] {
				continue
			}
			if f, ok := st.failures[id]; ok && f.coolingDown(time.Now()) {
				if settledNight(f.Reason) {
					continue // settled: the site's or the kept version stays; no job, not deferred
				}
				s.Failures = append(s.Failures, f)
				s.Deferred++
				if runErr == nil {
					runErr = ErrRetry
				}
				continue // cooling down is not an actionable job
			}
			if jobs >= c.MaxJobs {
				s.Deferred++
				return s, runErr
			}
			attempted[id] = true
			jobs++
			if e = cl.mergeReference(ctx, c, st, id, &s); e != nil {
				if e == errServerScored || e == errAppVersionKept || e == errWorkerVersionKept {
					continue // retired, reported and held in mergePublication
				}
				if e == ErrSourceLimit {
					s.SourceLimited++
					continue
				}
				if e == ErrAuth || e == ErrLocal {
					return s, e
				}
				s.Deferred++
				if ce := recordFailure(id, e); ce != nil {
					return s, ce
				}
				if ctx.Err() != nil {
					return s, ErrBudget
				}
				continue
			}
			if e = st.clearFailure(id); e != nil {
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
	// Live journal recovery remains actionable even outside waiting, so retain
	// its retry deadline. Retire only absent nights with no unfinished intent.
	for _, entry := range st.pending {
		delete(unseen, entry.NightID)
	}
	if len(unseen) > 0 {
		for id := range unseen {
			delete(st.failures, id)
		}
		if e := st.saveFailures(); e != nil {
			return s, e
		}
	}
	// Score jobs come after verify and merge, on the run's remaining job
	// slots. off (the default) leases none.
	if e := cl.runScoreJobs(ctx, c, st, &s, c.MaxJobs-jobs); e != nil {
		if e == ErrAuth || e == ErrLocal {
			return s, e
		}
		if runErr == nil {
			runErr = e
		}
	}
	return s, runErr
}
