package upload

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// r7BlockTransport reports progress in its n-th raw send (from block on)
// and holds that send until released.
type r7BlockTransport struct {
	*siteTransport
	block   int32
	calls   atomic.Int32
	reached chan struct{}
	release chan struct{}
}

func (b *r7BlockTransport) UploadRaw(ctx context.Context, in RawInput) error {
	if b.calls.Add(1) >= b.block {
		if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
			report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
		}
		b.reached <- struct{}{}
		select {
		case <-b.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return b.siteTransport.UploadRaw(ctx, in)
}

func r7Blocked(t *testing.T, block int32, jobs int) (*Manager, *r7BlockTransport) {
	t.Helper()
	b := &r7BlockTransport{siteTransport: newSiteTransport(true), block: block, reached: make(chan struct{}, 4), release: make(chan struct{})}
	m, err := newManager(t.TempDir(), b, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	t.Cleanup(func() { close(b.release) })
	m.retryBase = time.Hour
	for i := 0; i < jobs; i++ {
		r5Queue(t, m, rawInput(t, []byte("synthetic r7 blocked "+string(rune('a'+i))+"\n")))
	}
	m.Start()
	select {
	case <-b.reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the blocked send never started")
	}
	return m, b
}

// r7BreakingRaw breaks the manager's saves, then fails the raw send.
type r7BreakingRaw struct {
	*siteTransport
	t *testing.T
	m *Manager
}

func (b *r7BreakingRaw) UploadRaw(ctx context.Context, in RawInput) error {
	r5BreakSaves(b.t, b.m)
	b.add("raw")
	return &Refusal{Status: 503, Code: "unavailable"}
}

// The precedence rows that only meet while a transfer runs.
func TestStatusR7RowsDuringTransfer(t *testing.T) {
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}.text()
	t.Run("progress-over-notice", func(t *testing.T) {
		// The first job's result stands (the second still queued, so the
		// queue's line is unchanged) when the second's transfer reports.
		m, _ := r7Blocked(t, 2, 2)
		m.mu.Lock()
		text, active := m.noticeLocked()
		m.mu.Unlock()
		if !active || text != r5Uploaded {
			t.Fatalf("setup: the first result is not the active notice: %q %v", text, active)
		}
		if s := m.Status(); s.Message != progress || !s.Busy {
			t.Fatalf("running transfer: %+v, want its progress %q", s, progress)
		}
	})
	t.Run("unlinked-over-progress", func(t *testing.T) {
		m, b := r7Blocked(t, 1, 1)
		if s := m.Status(); s.Message != progress {
			t.Fatalf("setup: %+v", s)
		}
		m.mu.Lock()
		b.testTransport.linked = false
		m.mu.Unlock()
		if s := m.Status(); s.Message != r5LinkLine {
			t.Fatalf("unlinked during a transfer: %+v, want %q", s, r5LinkLine)
		}
	})
}

// Each clear condition of the event notice (statusNotice), one at a time.
func TestStatusR7NoticeClears(t *testing.T) {
	t.Run("queue-change-is-final", func(t *testing.T) {
		// The queue changed and changed back before anyone read the line:
		// the event was about the queue before the change, so it is gone.
		m, err := newManager(t.TempDir(), newSiteTransport(true), true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		in := rawInput(t, []byte("synthetic r7 queue change\n"))
		m.mu.Lock()
		m.recordLocked("synthetic event", false)
		before := m.state
		s := m.state
		s.Jobs = append(append([]queued(nil), s.Jobs...), queued{ID: "r7", Input: in})
		e1 := m.saveLocked(s)
		e2 := m.saveLocked(before)
		m.mu.Unlock()
		if e1 != nil || e2 != nil {
			t.Fatal(e1, e2)
		}
		if s := m.Status(); s.Message != toggleLinked || s.Pending != 0 {
			t.Fatalf("after the queue changed and back: %+v", s)
		}
	})
	t.Run("selected-job-me-failure-ends-at-officer-answer", func(t *testing.T) {
		x := newSiteTransport(true)
		m, err := newManager(t.TempDir(), x, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		m.retryBase = time.Hour
		failure := errors.New("synthetic network failure")
		x.set(true, failure)
		r5Queue(t, m, rawInput(t, []byte("synthetic r7 selected me failure\n")))
		m.Start()
		waitStatus(t, m, func(s Status) bool {
			return !s.Busy && s.Message == failure.Error() && strings.Contains(x.seen(), "me")
		})
		x.set(true, nil)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		// r8: the worker is still in its retry backoff after the failed /me,
		// so the queue's line is the retry line with when (proxy R1), not
		// the quiet line.
		m.mu.Lock()
		want := "An upload attempt failed; retrying at " + m.retryAt.Local().Format("15:04") + ". The local file is kept."
		m.mu.Unlock()
		if s := m.Status(); s.Message != want || s.Message == failure.Error() || s.Pending != 1 {
			t.Fatalf("after a /me answered: %+v, want the queue's line %q", s, want)
		}
	})
	t.Run("failed-send-save-failure-is-shown", func(t *testing.T) {
		// Saves break during the send: the failure count cannot be saved.
		x := &r7BreakingRaw{siteTransport: newSiteTransport(true), t: t}
		m, err := newManager(t.TempDir(), x, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		m.retryBase = time.Hour
		x.m = m
		r5Queue(t, m, rawInput(t, []byte("synthetic r7 failed send save\n")))
		m.Start()
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "raw") })
		if s.Message != "Could not save upload settings. Local files are kept." || s.Pending != 1 {
			t.Fatalf("a failed send whose count could not be saved: %+v", s)
		}
	})
	t.Run("verification-wait-shows-its-progress", func(t *testing.T) {
		m, x := r5ExitManager(t)
		wait := &verificationWait{progress: FinishProgress{VerifiedParts: 1, TotalParts: 2}, unit: time.Hour}
		x.rawErr = wait
		r5Queue(t, m, rawInput(t, []byte("synthetic r7 verification wait\n")))
		m.Start()
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "raw") })
		if s.Message != wait.Error() || s.Pending != 1 {
			t.Fatalf("verification wait: %+v, want %q", s, wait.Error())
		}
	})
	t.Run("resume-save-failure-is-shown", func(t *testing.T) {
		// A stopped job's wait ends but saving its resume fails: the
		// failure is the event (the job stays stopped).
		x := newSiteTransport(true)
		m, err := newManager(t.TempDir(), x, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		in := rawInput(t, []byte("synthetic r7 resume save\n"))
		m.mu.Lock()
		m.state.Jobs = []queued{{ID: "r7", Input: in, Stopped: true, RetryAfter: time.Now().Add(-time.Minute)}}
		m.mu.Unlock()
		restore := r5BreakSaves(t, m)
		defer restore()
		m.mu.Lock()
		saveErr := m.saveLocked(m.state)
		m.mu.Unlock()
		if saveErr == nil {
			t.Fatal("setup: saves still work")
		}
		m.Start()
		m.Wake()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != saveErr.Error() {
			t.Fatalf("resume save failure: %+v, want %q", s, saveErr.Error())
		}
	})
}
