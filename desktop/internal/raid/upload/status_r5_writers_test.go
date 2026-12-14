package upload

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Out-of-pass status writers (STATE lists file:line): the constructor's link
// line, Enqueue's quiet line, and the transfer progress callback. The worker
// may overwrite their line on its next pass, but the line it leaves must still
// mean what the live state means.

const r5LinkLine = "Link to relaxbro.app to upload finished raid combat logs."

// r5Wakes makes sure at least one full wake has run (the kick buffer holds
// one, so the second drain returns after the first wake finished).
func r5Wakes(t *testing.T, m *Manager) {
	t.Helper()
	workerDrained(t, m)
	workerDrained(t, m)
}

// The constructor's line, then the next pass.
func TestStatusR5WriterConstructor(t *testing.T) {
	t.Run("unlinked-stays-link-line", func(t *testing.T) {
		// A never-linked client has no link notice: the line itself must say
		// the PC is not linked.
		f := newSiteTransport(true)
		f.testTransport.linked = false
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		if got := m.Status().Message; got != r5LinkLine {
			t.Fatalf("constructor line %q", got)
		}
		m.Start()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != r5LinkLine || s.Linked {
			t.Fatalf("unlinked after a pass: %+v", s)
		}
	})
	t.Run("unlinked-with-job-stays-link-line", func(t *testing.T) {
		// Enqueue refuses while unlinked: the job was queued while linked,
		// then the link went away (newManager writes the link line again).
		f := newSiteTransport(true)
		dir := t.TempDir()
		m, err := newManager(dir, f, true)
		if err != nil {
			t.Fatal(err)
		}
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 writer unlinked job\n")))
		m.Close()
		f.testTransport.linked = false
		m, err = newManager(dir, f, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		m.Start()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != r5LinkLine || s.Pending != 1 || f.seen() != "" {
			t.Fatalf("unlinked job after a pass: %+v calls=%s", s, f.seen())
		}
	})
	t.Run("linked-becomes-idle", func(t *testing.T) { // pin
		m, _ := r5ExitManager(t)
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
		r5Wakes(t, m)
		if s := m.Status(); s.Message != toggleLinked || !s.Linked {
			t.Fatalf("linked after a pass: %+v", s)
		}
	})
	t.Run("disabled-stays-off", func(t *testing.T) { // pin
		m, _ := r5ExitManager(t)
		if err := m.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
		m.Start()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != "Uploads are off. Local combat logs are kept." {
			t.Fatalf("disabled after a pass: %+v", s)
		}
	})
	t.Run("relink-needed-keeps-notice", func(t *testing.T) { // pin
		f := &noticeTransport{siteTransport: newSiteTransport(true), notice: "This PC needs to be linked again"}
		f.testTransport.linked = false
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		m.Start()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != f.notice {
			t.Fatalf("relink notice after a pass: %+v", s)
		}
	})
}

type noticeTransport struct {
	*siteTransport
	notice string
}

func (n *noticeTransport) LinkNotice() string { return n.notice }

// Enqueue's line, then the next pass.
func TestStatusR5WriterEnqueue(t *testing.T) {
	fresh := func(t *testing.T) RawInput {
		_, in := foundInput(t, []byte("synthetic r5 writer enqueue\n"))
		at := time.Now()
		if err := os.Chtimes(in.Path, at, at); err != nil {
			t.Fatal(err)
		}
		return in
	}
	t.Run("selected-quiet-wait", func(t *testing.T) { // pin
		m, _ := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		r5Queue(t, m, fresh(t))
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
		r5Wakes(t, m)
		if s := m.Status(); s.Message != errSourceBusy.Error() || s.Pending != 1 {
			t.Fatalf("enqueue then pass: %+v", s)
		}
	})
	t.Run("held-site-unknown", func(t *testing.T) { // pin
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		x.answer(unknownSite)
		r5Queue(t, m, fresh(t))
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == UploadOnlySiteHeld })
		r5Wakes(t, m)
		if s := m.Status(); s.Message != UploadOnlySiteHeld || s.Pending != 1 {
			t.Fatalf("held enqueue then pass: %+v", s)
		}
	})
	t.Run("quota-stays-quota", func(t *testing.T) { // pin
		m, x := r5ExitManager(t)
		m.mu.Lock()
		s := m.state
		s.QuotaUntil = time.Now().Add(time.Hour)
		err := m.saveLocked(s)
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 writer quota\n")))
		m.Start()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != QuotaNotice || s.Pending != 1 || strings.Contains(x.seen(), "raw") {
			t.Fatalf("quota enqueue then pass: %+v", s)
		}
	})
	t.Run("disabled-stays-off", func(t *testing.T) { // pin
		// Enqueue refuses while off: Enqueue's line, then the opt-out.
		m, x := r5ExitManager(t)
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 writer off\n")))
		if err := m.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
		m.Start()
		r5Wakes(t, m)
		if s := m.Status(); s.Message != "Uploads are off. Local combat logs are kept." || x.seen() != "" {
			t.Fatalf("disabled enqueue then pass: %+v", s)
		}
	})
	t.Run("site-off-removed", func(t *testing.T) { // pin
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		x.set(false, nil)
		r5Queue(t, m, fresh(t))
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
		r5Wakes(t, m)
		if s := m.Status(); s.Message == errSourceBusy.Error() || strings.HasPrefix(s.Message, "Waiting") || s.Pending != 0 {
			t.Fatalf("site-off enqueue then pass: %+v", s)
		}
	})
}

// progressTransport reports transfer progress from inside UploadRaw (the
// callback writes the line while the worker is unlocked), then fails or not.
type progressTransport struct {
	*siteTransport
	fail error
}

func (p *progressTransport) UploadRaw(ctx context.Context, in RawInput) error {
	if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
		report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
	}
	if p.fail != nil {
		p.add("raw")
		return p.fail
	}
	return p.siteTransport.UploadRaw(ctx, in)
}

// The progress line, then the pass that owns the transfer ends.
func TestStatusR5WriterProgress(t *testing.T) {
	run := func(t *testing.T, fail error) (*Manager, *progressTransport) {
		p := &progressTransport{siteTransport: newSiteTransport(true), fail: fail}
		m, err := newManager(t.TempDir(), p, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		m.retryBase = time.Hour
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 writer progress\n")))
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(p.seen(), "raw") })
		r5Wakes(t, m)
		return m, p
	}
	t.Run("success-says-uploaded", func(t *testing.T) { // pin
		m, _ := run(t, nil)
		if s := m.Status(); s.Message != r5Uploaded || s.Pending != 0 {
			t.Fatalf("after progress and success: %+v", s)
		}
	})
	t.Run("failure-says-failure", func(t *testing.T) { // pin
		unavailable := &Refusal{Status: 503, Code: "unavailable"}
		m, _ := run(t, unavailable)
		if s := m.Status(); strings.HasPrefix(s.Message, "Verifying") || s.Pending != 1 {
			t.Fatalf("after progress and failure: %+v", s)
		}
	})
}
