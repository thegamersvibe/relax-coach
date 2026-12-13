package upload

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// r7cTransport's first raw send reports progress and holds until released;
// every send then finishes confirmed (fail == nil) or with fail.
type r7cTransport struct {
	*siteTransport
	gen     atomic.Uint64
	sends   atomic.Int32
	fail    error
	reached chan struct{}
	release chan struct{}
}

func (x *r7cTransport) linkGeneration() uint64 { return x.gen.Load() }

func (x *r7cTransport) UploadRaw(ctx context.Context, in RawInput) error {
	if x.sends.Add(1) == 1 {
		if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
			report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
		}
		x.reached <- struct{}{}
		select {
		case <-x.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if x.fail != nil {
		x.add("raw")
		return x.fail
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

// hermes r7 ruling (1): a finished transfer's progress text goes away, so its
// OUTCOME must stay visible: the result notice shows (not the bare live line,
// not the progress) until its own clear condition fires.
func TestStatusR7FinishedTransferShowsResult(t *testing.T) {
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}.text()
	run := func(t *testing.T, fail error) (*Manager, *r7cTransport) {
		t.Helper()
		x := &r7cTransport{siteTransport: newSiteTransport(true), fail: fail, reached: make(chan struct{}, 4), release: make(chan struct{}, 4)}
		m, err := newManager(t.TempDir(), x, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		m.retryBase = time.Hour
		r5Queue(t, m, rawInput(t, []byte("synthetic r7c finished transfer\n")))
		m.Start()
		select {
		case <-x.reached:
		case <-time.After(10 * time.Second):
			t.Fatal("the transfer never started")
		}
		if s := m.Status(); s.Message != progress || !s.Busy {
			t.Fatalf("setup: running transfer shows %+v, want its progress", s)
		}
		x.release <- struct{}{}
		return m, x
	}
	liveLine := func(m *Manager) string {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.queueNoticeLocked()
	}
	t.Run("success-shows-confirmed-result", func(t *testing.T) {
		m, x := run(t, nil)
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
		live := liveLine(m)
		if s.Message != r5Uploaded || s.Message == live || s.Message == progress {
			t.Fatalf("finished, confirmed transfer: %q, want the result %q (live line %q)", s.Message, r5Uploaded, live)
		}
		// No state change: a wake leaves the result standing.
		m.Wake()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != r5Uploaded {
			t.Fatalf("after a wake with no change: %q, want the result still", s.Message)
		}
		// Its clear condition (a link generation change) ends it.
		x.gen.Add(1)
		if s := m.Status(); s.Message != toggleLinked {
			t.Fatalf("after a link change: %q, want the live line %q", s.Message, toggleLinked)
		}
	})
	t.Run("failure-shows-reason", func(t *testing.T) {
		// A refusal that stops the job: nothing is retried, so a wake
		// changes no state at all.
		reason := &Refusal{Status: 400, Code: "bad_request"}
		m, x := run(t, reason)
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message != progress })
		live := liveLine(m)
		want := reason.Error() + " This upload has stopped; local files are kept."
		if s.Message != want || s.Message == live || s.Pending != 1 {
			t.Fatalf("finished, refused transfer: %+v, want the reason %q (live line %q)", s, want, live)
		}
		m.Wake()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != want || x.sends.Load() != 1 {
			t.Fatalf("after a wake with no change: %q (sends %d), want the reason still", s.Message, x.sends.Load())
		}
		x.gen.Add(1)
		if s := m.Status(); s.Message != live || s.Message == want {
			t.Fatalf("after a link change: %q, want the live line %q", s.Message, live)
		}
	})
	t.Run("transient-failure-shows-reason", func(t *testing.T) {
		// A retryable send error keeps the job queued with no stored wait
		// (the backoff is the worker's timer), so a manual wake retries: the
		// retries fail the same way (the third failure stops the job) and the
		// line still carries the reason. The send count is not pinned.
		reason := errors.New("synthetic send failure: connection reset by the site")
		m, x := run(t, reason)
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message != progress })
		live := liveLine(m)
		if s.Message != reason.Error() || s.Message == live || s.Pending != 1 {
			t.Fatalf("finished, failed transfer: %+v, want the reason %q (live line %q)", s, reason.Error(), live)
		}
		m.Wake()
		r5Wakes(t, m)
		s = m.Status()
		live = liveLine(m)
		if !strings.HasPrefix(s.Message, reason.Error()) || s.Message == live || x.sends.Load() < 2 {
			t.Fatalf("after a wake (retries that fail the same way): %q (sends %d), want the reason", s.Message, x.sends.Load())
		}
		x.gen.Add(1)
		if s := m.Status(); s.Message != live || strings.HasPrefix(s.Message, reason.Error()) {
			t.Fatalf("after a link change: %q, want the live line %q", s.Message, live)
		}
	})
}
