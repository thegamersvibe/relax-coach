package upload

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// pxRelinkTransport reports transfer progress from inside the upload-only raw
// send, then blocks until the pass is cancelled (a relink stops it).
type pxRelinkTransport struct {
	*siteTransport
	gen     atomic.Uint64
	entered chan struct{}
}

func (p *pxRelinkTransport) linkGeneration() uint64 { return p.gen.Load() }

func (p *pxRelinkTransport) UploadRaw(ctx context.Context, in RawInput) error {
	p.add("raw")
	if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
		report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
	}
	close(p.entered)
	<-ctx.Done()
	return ctx.Err()
}

// A failed /me, then an upload-only transfer that reports progress, then a
// relink that stops the transfer. The new link's /me does not say whether the
// site scores uploaded logs, so the job is held and nothing transfers. The
// line must say the job is held, not show the stopped transfer's progress.
func TestProxyR5RelinkLeavesProgressLine(t *testing.T) {
	x := &pxRelinkTransport{siteTransport: newSiteTransport(true), entered: make(chan struct{})}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	m.retryBase = time.Hour
	t.Cleanup(m.Close)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, found := foundInput(t, []byte("synthetic proxy r5 relink progress\n"))
	r5Queue(t, m, found)

	// Pass 1: the /me fails (offline); the site is unknown, the job held.
	offline := errors.New("synthetic offline")
	x.set(true, offline)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == offline.Error() })

	// Officer's /me answers on: pass 2 sends the upload-only job and reports progress.
	x.set(true, nil)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-x.entered:
	case <-time.After(3 * time.Second):
		t.Fatalf("upload-only send did not start: %+v calls=%s", m.Status(), x.seen())
	}
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}.text()
	if s := m.Status(); s.Message != progress {
		t.Fatalf("progress not shown: %+v", s)
	}

	// The PC is linked again during the transfer; the new link's /me does not
	// say whether the site scores (unknown): the job is held.
	x.answer(unknownSite)
	x.gen.Add(1)
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(x.seen(), "me") >= 5 })
	workerDrained(t, m)
	s := m.Status()
	if s.Pending != 1 {
		t.Fatalf("job not held: %+v calls=%s", s, x.seen())
	}
	if s.Message != UploadOnlySiteHeld {
		t.Fatalf("held job after relink shows %q, want the held line; calls=%s", s.Message, x.seen())
	}
}

// An unlinked PC (the site revoked this device: a link notice) while a quota
// gate from the old link is active: nothing is sent until the PC is linked
// again, so the line must ask for the link, not promise a later retry.
func TestProxyR5UnlinkedUnderQuotaShowsLinkNotice(t *testing.T) {
	f := &noticeTransport{siteTransport: newSiteTransport(true), notice: "Link this PC again in Settings"}
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.mu.Lock()
	s := m.state
	s.QuotaUntil = time.Now().Add(time.Hour)
	err = m.saveLocked(s)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f.testTransport.linked = false
	m.Start()
	r5Wakes(t, m)
	if st := m.Status(); st.Message != f.notice || st.Linked {
		t.Fatalf("unlinked under quota shows %q (linked=%v), want %q", st.Message, st.Linked, f.notice)
	}
}
