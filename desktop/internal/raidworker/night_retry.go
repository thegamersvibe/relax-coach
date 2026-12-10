package raidworker

import (
	"context"
	"errors"
	"time"
)

type DroppedSource struct {
	NightID string `json:"nightId"`
	RawHash string `json:"rawHash"`
}

type NightFailure struct {
	NightID       string    `json:"nightId"`
	Reason        string    `json:"reason"`
	Field         string    `json:"field,omitempty"`
	Attempts      int       `json:"attempts"`
	NextRetry     time.Time `json:"nextRetry"`
	DroppedHashes []string  `json:"droppedHashes,omitempty"`
}

var failureReasons = []error{ErrConfig, ErrProtocol, ErrTransfer, ErrIntegrity, ErrRetry, ErrChanged, ErrMismatch, ErrBudget, ErrPackUnavailable, ErrPipelineNight, ErrPackBuild, ErrPackLimit, ErrMemory, ErrParseBudget, ErrMembership, ErrNightIdentity, ErrTrimDifference, errUploadConflict, errPartsPending, errNotFound, errAppVersionKept}

func validFailureReason(reason string) bool {
	for _, e := range failureReasons {
		if reason == e.Error() {
			return true
		}
	}
	return false
}

// failureReason is the journal reason for err: its first known reason, else
// retry_required.
func failureReason(err error) error {
	for _, allowed := range failureReasons {
		if errors.Is(err, allowed) {
			return allowed
		}
	}
	return ErrRetry
}

// journalCause is what a failed merge is journaled as, given how the run's
// context ended, and whether it is journaled at all. Only a failure the end
// itself produced (a cut request, transfer_incomplete, or a budget check,
// budget_exhausted) is the run's end rather than the night's: the budget
// deadline journals it as budget_exhausted; a parent cancel (SIGTERM or an
// interrupt shutting the worker down) is not journaled, so the night keeps its
// attempts and retry time. Any other failure, like a deterministic pack
// refusal returned before the run ended, keeps its own reason and cap.
//
// Known limit (accepted on #137): ctx.Err() is read when the failure is
// journaled, not when it happened. A transfer failure that happened just
// before the run ended, such as an object GET answered 503 (download's
// transfer_incomplete) with the shutdown or deadline arriving during the
// merge's deferred cleanup, is attributed to the end: not journaled on a
// shutdown, budget_exhausted at the deadline. The window is short and costs
// at most one retry that is not counted.
func journalCause(ctx context.Context, cause error) (error, bool) {
	reason := failureReason(cause)
	if ctx.Err() == nil || (reason != ErrTransfer && reason != ErrBudget) {
		return cause, true
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrBudget, true
	}
	return nil, false
}

func (s *state) failNight(id string, err error, drops []DroppedSource) (NightFailure, error) {
	f := s.failures[id]
	f.NightID, f.Reason = id, failureReason(err).Error()
	f.Field = ""
	var difference *trimDifference
	if errors.As(err, &difference) {
		f.Field = difference.Field
	}
	if f.Attempts < 1_000_000 {
		f.Attempts++
	}
	// A changed trimmed identity and the pipeline pack refusals are
	// deterministic for the same source bytes: wait up to a day between tries.
	cap := time.Hour
	switch f.Reason {
	case ErrNightIdentity.Error(), ErrPipelineNight.Error(), ErrPackBuild.Error(), ErrPackLimit.Error():
		cap = 24 * time.Hour
	}
	delay := time.Minute
	for i := 1; i < f.Attempts && delay < cap; i++ {
		delay *= 2
	}
	if delay > cap {
		delay = cap
	}
	f.NextRetry = time.Now().UTC().Add(delay)
	f.DroppedHashes = nil
	for _, d := range drops {
		if d.NightID == id {
			f.DroppedHashes = append(f.DroppedHashes, d.RawHash)
		}
	}
	s.failures[id] = f
	return f, s.saveFailures()
}

// appVersionRecheck is how long a night whose app version was kept is skipped
// while waiting still offers it: a 409 does not change the site's waiting
// query, so without the mark every run would rebuild the night only to keep
// the app's version again. New uploads can change the composition, so the
// night is rebuilt once per window, the deterministic refusals' one-day cap.
const appVersionRecheck = 24 * time.Hour

// keepAppVersion marks night id as app_version_kept in failures.json. It is a
// settled outcome, not a failure: the waiting loop skips it quietly until the
// mark expires, and the unseen cleanup drops it once waiting stops offering it.
func (s *state) keepAppVersion(id string) error {
	f := s.failures[id]
	f.NightID, f.Reason, f.Field, f.DroppedHashes = id, errAppVersionKept.Error(), "", nil
	if f.Attempts < 1_000_000 {
		f.Attempts++
	}
	f.NextRetry = time.Now().UTC().Add(appVersionRecheck)
	s.failures[id] = f
	return s.saveFailures()
}

// maxRetryAhead bounds a saved retry deadline. No reason waits longer than a
// day: failNight caps every backoff at an hour or a day, and appVersionRecheck
// is a day. A deadline further ahead (a hand-edited failures.json, a clock set
// back after the mark) would skip the night silently for that long, so it
// counts as due now and the night is rebuilt and re-marked.
const maxRetryAhead = 48 * time.Hour

// coolingDown reports whether f's saved deadline still holds its night back
// at now: it is ahead of now, and no more than maxRetryAhead ahead.
func (f NightFailure) coolingDown(now time.Time) bool {
	return now.Before(f.NextRetry) && !f.NextRetry.After(now.Add(maxRetryAhead))
}

func (s *state) clearFailure(id string) error {
	if _, ok := s.failures[id]; !ok {
		return nil
	}
	delete(s.failures, id)
	return s.saveFailures()
}
