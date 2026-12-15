package upload

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Weak note (buiden-proxy via Mani): with the site unknown, a STOPPED
// upload-only job is not held (it is not pending at all), so the line is
// never the held line.
func TestStatusR7bStoppedUploadOnlyIsNotHeld(t *testing.T) {
	for _, alone := range []bool{true, false} {
		name := map[bool]string{true: "alone", false: "with-scored"}[alone]
		t.Run(name, func(t *testing.T) {
			m, err := newManager(t.TempDir(), newSiteTransport(true), true)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			_, found := foundInput(t, []byte("synthetic r7b stopped upload-only "+name+"\n"))
			jobs := []queued{{ID: "stopped", Input: found, Stopped: true}}
			want := "This upload has stopped; local files are kept."
			if !alone {
				jobs = append(jobs, queued{ID: "scored", Input: rawInput(t, []byte("synthetic r7b scored\n"))})
				want = "Waiting for the combat log to be quiet for five minutes."
			}
			m.mu.Lock()
			m.state.Jobs = jobs
			site := m.site
			m.mu.Unlock()
			if site != siteUnknown {
				t.Fatalf("setup: site %v, want unknown", site)
			}
			if s := m.Status(); s.Message != want {
				t.Fatalf("stopped upload-only job, site unknown: %q, want %q", s.Message, want)
			}
		})
	}
}

// r7bGenBlock is r7BlockTransport with a device link generation.
type r7bGenBlock struct {
	*r7BlockTransport
	gen atomic.Uint64
}

func (b *r7bGenBlock) linkGeneration() uint64 { return b.gen.Load() }

// Transfer progress is the running transfer's under the link it started
// with: a link generation change ends it, even while a scored transfer (which
// a relink does not stop) is still running.
func TestStatusR7bProgressEndsAtLinkChange(t *testing.T) {
	b := &r7bGenBlock{r7BlockTransport: &r7BlockTransport{siteTransport: newSiteTransport(true), block: 1, reached: make(chan struct{}, 4), release: make(chan struct{})}}
	m, err := newManager(t.TempDir(), b, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	t.Cleanup(func() { close(b.release) })
	m.retryBase = time.Hour
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	r5Queue(t, m, rawInput(t, []byte("synthetic r7b progress link change\n")))
	m.Start()
	select {
	case <-b.reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the blocked send never started")
	}
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}.text()
	if s := m.Status(); s.Message != progress || !s.Busy {
		t.Fatalf("setup: %+v", s)
	}
	b.gen.Add(1)
	if s := m.Status(); s.Message == progress {
		t.Fatalf("progress kept across a link change: %+v", s)
	} else if s.Message != "Waiting for the combat log to be quiet for five minutes." {
		t.Fatalf("after the link change: %+v, want the queue's line", s)
	}
}
