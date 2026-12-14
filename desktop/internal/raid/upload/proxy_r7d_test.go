package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// pxdInputAt writes b at path (quiet) and returns a scored input for it.
func pxdInputAt(t *testing.T, path string, b []byte) RawInput {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	n, _ := json.Marshal(map[string]any{"formatVersion": 1, "kind": "raid", "nightId": strings.Repeat("a", 64), "loggers": []string{"Example-Logger-Realm"}, "sourceLog": map[string]any{"sha256": sum(b), "bytes": len(b)}, "fights": []any{map[string]any{"type": "boss", "partial": false, "id": strings.Repeat("b", 64)}}})
	return RawInput{Path: path, Nights: []NightFile{{Name: "raid-20260101-aaaaaaaa.json", Bytes: n}}}
}

// pxdHoldTransport: every raw send signals reached and holds until released
// or cancelled; no progress is reported (as while parts upload).
type pxdHoldTransport struct {
	*siteTransport
	sends   atomic.Int32
	reached chan struct{}
	release chan struct{}
}

func (x *pxdHoldTransport) UploadRaw(ctx context.Context, in RawInput) error {
	x.sends.Add(1)
	x.reached <- struct{}{}
	select {
	case <-x.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

// P-A: a newly written snapshot of the log being sent replaces the queued
// job and stops its transfer (Enqueue's cancelActive). That stop is not a
// failure of the upload: the line must not show Go's "context canceled"
// while the replacement is sent.
func TestProxyR7dReplacementShowsNoContextCanceled(t *testing.T) {
	x := &pxdHoldTransport{siteTransport: newSiteTransport(true), reached: make(chan struct{}, 4), release: make(chan struct{})}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	t.Cleanup(func() { close(x.release) })
	m.retryBase = time.Hour
	first := rawInput(t, []byte("synthetic r7d replacement first\n"))
	r5Queue(t, m, first)
	m.Start()
	select {
	case <-x.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("first send never started")
	}
	// The log grew: the new score's snapshot replaces the queued one.
	second := pxdInputAt(t, first.Path, []byte("synthetic r7d replacement first\nsynthetic r7d replacement grown\n"))
	r5Queue(t, m, second)
	select {
	case <-x.reached:
	case <-time.After(5 * time.Second):
		t.Fatalf("replacement send never started: %+v calls=%s", m.Status(), x.seen())
	}
	s := m.Status()
	t.Logf("during the replacement's transfer: %+v", s)
	if strings.Contains(s.Message, context.Canceled.Error()) {
		t.Fatalf("replacement transfer shows %q (the superseded transfer's cancellation), pending=%d", s.Message, s.Pending)
	}
}

// P-B: a STOPPED upload-only job with the site unknown is not held, so it
// must not turn an idle refresh wake into a full pass that wipes a finished
// transfer's result (without the stopped job, the same wake keeps it:
// TestStatusR7FinishedTransferShowsResult).
func TestProxyR7dStoppedUploadOnlyKeepsResult(t *testing.T) {
	for _, withStopped := range []bool{false, true} {
		name := map[bool]string{false: "control-no-stopped-job", true: "with-stopped-upload-only"}[withStopped]
		t.Run(name, func(t *testing.T) {
			x := newSiteTransport(true)
			x.answer(unknownSite) // the site does not say whether it scores
			m, err := newManager(t.TempDir(), x, true)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(m.Close)
			m.retryBase = time.Hour
			if withStopped {
				_, found := foundInput(t, []byte("synthetic r7d stopped upload-only\n"))
				m.mu.Lock()
				m.state.Jobs = []queued{{ID: "stopped", Input: found, Stopped: true}}
				m.mu.Unlock()
			}
			r5Queue(t, m, rawInput(t, []byte("synthetic r7d scored result\n")))
			want := map[bool]int{false: 0, true: 1}[withStopped]
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == want && s.Message == r5Uploaded })
			workerDrained(t, m)
			if s = m.Status(); s.Message != r5Uploaded {
				t.Fatalf("setup: %+v", s)
			}
			// Later, an ordinary wake (nothing changed in the queue).
			later := time.Now().Add(2*time.Hour + MeRefreshInterval)
			m.mu.Lock()
			m.now = func() time.Time { return later }
			m.mu.Unlock()
			calls := strings.Count(x.seen(), "me")
			m.Wake()
			waitStatus(t, m, func(Status) bool { return strings.Count(x.seen(), "me") > calls })
			waitStatus(t, m, func(s Status) bool { return !s.Busy })
			r5Wakes(t, m)
			if s := m.Status(); s.Message != r5Uploaded {
				t.Fatalf("after an idle wake: %q (pending %d), want the finished transfer's result %q; calls=%s", s.Message, s.Pending, r5Uploaded, x.seen())
			}
		})
	}
}

// pxdReportTransport reports progress, holds, and on `again` reports the
// same progress once more (a finish poll), then holds until released.
type pxdReportTransport struct {
	*siteTransport
	gen      atomic.Uint64
	reached  chan struct{}
	again    chan struct{}
	reported chan struct{}
	release  chan struct{}
}

func (x *pxdReportTransport) linkGeneration() uint64 { return x.gen.Load() }
func (x *pxdReportTransport) UploadRaw(ctx context.Context, in RawInput) error {
	report, _ := ctx.Value(finishProgressKey{}).(func(FinishProgress))
	report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
	x.reached <- struct{}{}
	select {
	case <-x.again:
	case <-ctx.Done():
		return ctx.Err()
	}
	report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
	x.reported <- struct{}{}
	select {
	case <-x.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

// P-C: transfer progress ends at a link change (owner ruling;
// TestStatusR7bProgressEndsAtLinkChange). A scored transfer the relink did
// not stop polls finish again and repeats the old link's checkpoint: the
// progress line must not come back.
func TestProxyR7dProgressStaysEndedAfterLinkChange(t *testing.T) {
	x := &pxdReportTransport{siteTransport: newSiteTransport(true), reached: make(chan struct{}, 1), again: make(chan struct{}, 1), reported: make(chan struct{}, 1), release: make(chan struct{})}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	t.Cleanup(func() { close(x.release) })
	m.retryBase = time.Hour
	r5Queue(t, m, rawInput(t, []byte("synthetic r7d progress repeat\n")))
	m.Start()
	select {
	case <-x.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("send never started")
	}
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}.text()
	if s := m.Status(); s.Message != progress {
		t.Fatalf("setup: %+v", s)
	}
	x.gen.Add(1)
	if s := m.Status(); s.Message == progress {
		t.Fatalf("pinned: progress kept across link change")
	}
	x.again <- struct{}{}
	<-x.reported
	if s := m.Status(); s.Message == progress {
		t.Fatalf("after a link change the old transfer's repeated checkpoint shows progress again: %+v", s)
	}
}

// P-E: a failed /me leaves a ready job in the worker's backoff (no stored
// wait). A successful /me (Officer's) clears the failed-/me notice; the
// queue is still cooling (nothing is sent until the backoff ends), so the
// line must not claim the job waits for the combat log to be quiet.
func TestProxyR7dMeRecoveredInBackoffNotQuietLine(t *testing.T) {
	x := newSiteTransport(true)
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	offline := errors.New("synthetic offline")
	x.set(true, offline)
	r5Queue(t, m, rawInput(t, []byte("synthetic r7d me backoff\n")))
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == offline.Error() })
	time.Sleep(100 * time.Millisecond) // no kick queued by the test (workerDrained leaves one)
	x.set(true, nil)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := m.Status()
	sends := strings.Count(x.seen(), "raw")
	t.Logf("after Officer ok: %+v calls=%s", s, x.seen())
	if s.Message == r5Queued && sends == 0 && !s.Busy {
		// confirm the worker really is cooling: nothing goes out on its own
		time.Sleep(300 * time.Millisecond)
		if strings.Count(x.seen(), "raw") == 0 && m.Status().Message == r5Queued {
			t.Fatalf("cooling queue (worker backoff, no send) shows %q", r5Queued)
		}
	}
}
