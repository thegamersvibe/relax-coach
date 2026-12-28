package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
)

// rescoreLine is the status row "progress" while a grown log is scored again.
const rescoreLine = "The combat log grew after it was scored. Scoring it again before uploading."

var errRescore = errors.New("The combat log grew after it was scored and could not be scored again:")

// SetRescorer supplies the scorer for a queued log that grew after it was
// scored. The callback reads the log again and returns the whole new input for
// the same path; it queues nothing itself.
func (m *Manager) SetRescorer(score func(context.Context, RawInput) (RawInput, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rescorer = score
}

// rescore replaces the active job, whose log is quiet again but no longer has
// the scored size, by a fresh score of the same log. It returns
// context.Canceled once the replacement is queued: this pass is superseded, as
// by any newer score. errSourceBusy: the log is written to again, so the job
// waits as before. Any other error stops the job with a recovery delay.
func (m *Manager) rescore(ctx context.Context, job *queued) error {
	m.mu.Lock()
	score := m.rescorer
	m.mu.Unlock()
	if score == nil {
		return errSourceChanged
	}
	if err := grownLog(ctx, job.Input); err != nil {
		return err
	}
	m.mu.Lock()
	if m.activeID == job.ID {
		m.progress = rescoreLine
		m.status.Revision++
	}
	m.mu.Unlock()
	next, err := score(ctx, job.Input)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && next.Path != job.Input.Path {
		err = errSourceChanged
	}
	if err == nil {
		// Longer again, with or without a new modification time: wait.
		if err = quietInput(next); errors.Is(err, errSourceChanged) {
			err = errSourceBusy
		}
	}
	if err == nil {
		err = m.enqueue(next, job)
	}
	if err == nil || errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, errSourceBusy) || errors.Is(err, errSourceUnavailable) {
		return err
	}
	return fmt.Errorf("%w %w", errRescore, err)
}

// grownLog checks that the log still begins with exactly the bytes that were
// scored: the same log with more in it. Another or a shortened log is
// errSourceChanged.
func grownLog(ctx context.Context, in RawInput) error {
	_, source, _, err := inputMetadata(in)
	if err != nil {
		return err
	}
	f, err := os.Open(in.Path)
	if err != nil {
		return errSourceUnavailable
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, contextReader{ctx, io.LimitReader(f, source.Bytes)})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errSourceUnavailable
	}
	if hex.EncodeToString(h.Sum(nil)) != source.SHA256 {
		return errSourceChanged
	}
	return nil
}

// carriedNight: the site already accepted this night (the same boss fights)
// from the shorter log. The new night file differs at least in the log's
// digest, so sending it would replace the stored night; it is not sent again.
func carriedNight(old *queued, n NightFile) bool {
	if old == nil {
		return false
	}
	for _, o := range old.Input.Nights {
		if nightIdentity(o) == nightIdentity(n) && nightAccepted(*old, o) {
			return true
		}
	}
	return false
}

// unchangedLocked: the job is still queued, active and as this pass took it.
func (m *Manager) unchangedLocked(job *queued) bool {
	for _, j := range m.state.Jobs {
		if j.ID == job.ID {
			return m.activeID == j.ID && !j.Stopped && reflect.DeepEqual(j.Input, job.Input)
		}
	}
	return false
}
