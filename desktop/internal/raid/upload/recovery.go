package upload

import (
	"context"
	"errors"
	"time"
)

type rawSuccessKey struct{}

func rawStepSucceeded(ctx context.Context) error {
	if reset, ok := ctx.Value(rawSuccessKey{}).(func() error); ok {
		return reset()
	}
	return nil
}

// Count consecutive failed raw attempts, not failures across successful steps.
// This is persisted immediately so progress also survives a later restart.
func (m *Manager) resetFailuresLocked(id string) error {
	for i, job := range m.state.Jobs {
		if job.ID == id && !job.Stopped && job.Failures != 0 {
			s := m.state
			s.Jobs = append([]queued(nil), s.Jobs...)
			s.Jobs[i].Failures = 0
			return m.saveLocked(s)
		}
	}
	return nil
}

// Retry is an explicit owner action; the whole-queue quota gate still applies.
func (m *Manager) Retry() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("Application is closing.")
	}
	if !m.enabledLocked() || !m.transport.Linked() {
		return errors.New("Enable uploads and link this app before retrying.")
	}
	if reset, ok := m.transport.(interface{ ClearNightRefusals() error }); ok {
		if err := reset.ClearNightRefusals(); err != nil {
			return err
		}
	}
	s := m.state
	resumeJobs(&s, time.Time{})
	if err := m.saveLocked(s); err != nil {
		return err
	}
	if m.refreshLocked(true) {
		m.heldUntil = time.Time{} // an owner action asks a held job's /me now
	}
	m.wakeLocked()
	return nil
}

func resumeJobs(s *uploadState, now time.Time) bool {
	s.Jobs = append([]queued(nil), s.Jobs...)
	changed := false
	for i := range s.Jobs {
		j := &s.Jobs[i]
		if j.Stopped && (now.IsZero() || !j.RetryAfter.IsZero() && !now.Before(j.RetryAfter)) {
			j.Stopped = false
			j.Verifying = false
			j.VerifyPolls = 0
			j.RetryAfter = time.Time{}
			if now.IsZero() {
				j.Failures = 0
			}
			changed = true
		}
	}
	return changed
}

func recoveryDelay(failures int) time.Duration {
	delay := time.Minute
	for i := 1; i < failures && delay < 30*time.Minute; i++ {
		delay *= 2
	}
	if delay > 30*time.Minute {
		delay = 30 * time.Minute
	}
	return delay
}

// Compare raw identity, not the filename or the night JSON encoding.
func sameRaw(a, b RawInput) bool {
	_, left, _, le := inputMetadata(a)
	_, right, _, re := inputMetadata(b)
	return le == nil && re == nil && left.SHA256 == right.SHA256
}

func mergeNights(old, next []NightFile) []NightFile {
	out := append([]NightFile(nil), old...)
	for _, night := range next {
		found := false
		for i := range out {
			if out[i].Name == night.Name {
				out[i] = night
				found = true
				break
			}
		}
		if !found {
			out = append(out, night)
		}
	}
	return out
}
