package upload

import (
	"context"
	"errors"
	"log"
	"time"
)

func (m *Manager) progressContext(ctx context.Context, id string) context.Context {
	gen := m.transportGen() // progress is this link's: a later link drops it
	ctx = context.WithValue(ctx, rawSuccessKey{}, func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.closed || !m.enabledLocked() || m.activeID != id || ctx.Err() != nil {
			return context.Canceled
		}
		return m.resetFailuresLocked(id)
	})
	return context.WithValue(ctx, finishProgressKey{}, func(progress FinishProgress) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if !m.closed && m.enabledLocked() && m.activeID == id && ctx.Err() == nil && m.transportGen() == gen {
			m.progress = progress.text() // live state of this transfer: the "progress" row
			m.status.Revision++
		}
	})
}

func (m *Manager) nextJobLocked() *queued {
	for _, job := range m.state.Jobs {
		if job.Stopped {
			continue
		}
		if !m.offerLocked() && pendingUploadOnly(job) {
			continue // never sent unless the build and this session's /me say server scoring is on
		}
		if !job.Stopped && !m.now().Before(job.RetryAfter) {
			return &job
		}
	}
	return nil
}

// Save before network admission so an interrupted attempt remains retireable.
func (m *Manager) markStarted(job *queued) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.enabledLocked() {
		return context.Canceled
	}
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID == job.ID && !s.Jobs[i].Stopped {
			job.Started = true
			if s.Jobs[i].RawInput == nil {
				frozen := job.Input
				s.Jobs[i].RawInput = &frozen
			}
			job.RawInput = s.Jobs[i].RawInput
			s.Jobs[i].Started = true
			s.Jobs[i].RetryAfter = time.Time{}
			return m.saveLocked(s)
		}
	}
	return context.Canceled
}

// startPrepContext hands the raw upload the job's saved start choice, or,
// when it has none yet, the hook that saves the choice of the start this
// upload makes (before any object is sent).
func (m *Manager) startPrepContext(ctx context.Context, job *queued) context.Context {
	if job.StartPrep != nil {
		return context.WithValue(ctx, startPrepKey{}, *job.StartPrep)
	}
	return context.WithValue(ctx, startPrepSaveKey{}, func(prep *PrepDescriptor) error {
		choice := startPrep{}
		if prep != nil {
			d := *prep
			choice.Prep = &d
		}
		// Only this pass may save its choice: a retire (Off) clears StartPrep
		// and queues the abandon; a canceled pass must not write it back onto
		// the resumed job.
		return m.updatePassJob(ctx, job, false, func(j *queued) { j.StartPrep = &choice })
	})
}

// Raw retries are bounded across worker wakes and restarts, not just HTTP calls.
// record re-records the pass's failure notice when this save changed it.
func (m *Manager) failedJobLocked(job queued, failure error, record func(string)) bool {
	if errors.Is(failure, context.Canceled) {
		return false
	}
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID != job.ID || s.Jobs[i].Stopped {
			continue
		}
		s.Jobs[i].Failures++
		stop := terminalRawFailure(failure) || s.Jobs[i].Failures >= 3
		if stop {
			retireJob(&s, s.Jobs[i])
			s.Jobs[i].RetryAfter = m.now().Add(recoveryDelay(s.Jobs[i].Failures))
		}
		if err := m.saveLocked(s); err != nil {
			record(err.Error())
			return false
		}
		if stop {
			record(failure.Error() + " This upload has stopped; local files are kept.")
		}
		// Not stopped: the queue's line is unchanged (no wait was set), so
		// the failure the pass recorded still stands.
		return stop
	}
	return false
}

func retireJob(s *uploadState, job queued) {
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID == job.ID {
			s.Jobs[i].Stopped = true
			// The saved start choice describes the site row this retire
			// abandons (and the start sweep may take the stopped job's
			// frozen copy): a resumed job derives its choice afresh.
			s.Jobs[i].StartPrep = nil
		}
	}
	_, source, _, err := inputMetadata(job.Input)
	if err == nil && job.Started && !containsStringValue(s.Abandon, source.SHA256) {
		s.Abandon = append(append([]string(nil), s.Abandon...), source.SHA256)
	}
}

func containsStringValue(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

func (m *Manager) abandonPending() {
	for {
		m.mu.Lock()
		if m.closed || !m.transport.Linked() || len(m.state.Abandon) == 0 {
			m.mu.Unlock()
			return
		}
		s := m.state
		hash := s.Abandon[0]
		s.Abandon = append([]string(nil), s.Abandon[1:]...)
		// At most one automatic attempt, even after restart. Abandon is best effort.
		err := m.saveLocked(s)
		m.mu.Unlock()
		if err != nil {
			log.Print("Guild upload abandon could not save its retirement.")
			return
		}
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		err = m.transport.AbandonRaw(ctx, hash)
		cancel()
		if err != nil {
			log.Print("Guild upload abandon did not complete; no automatic retry.")
		}
	}
}
