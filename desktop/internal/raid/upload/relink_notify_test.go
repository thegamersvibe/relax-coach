package upload

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func notifyAwait(t *testing.T, ch <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(message)
	}
}

// No Status call, including in helpers: the transfer's entry barrier proves
// the worker is waiting inside UploadRaw before PollLink and Wake execute.
func TestRelinkNotifyWakeCancelsWithoutStatus(t *testing.T) {
	c, s := newRelinkSite(t)
	tr := &blockingRaw{Client: c, entered: make(chan struct{}), stopped: make(chan struct{})}
	m, _ := relinkQueue(t, tr)
	m.Start()
	notifyAwait(t, tr.entered, "worker never entered UploadRaw")
	relinkB(t, c, s, relinkOfficerUnknown)
	m.Wake()
	notifyAwait(t, tr.stopped, "Wake alone did not cancel the old transfer")
	m.Close() // joins the worker, not a sleep-based settle assumption
}

// The real Client has already sent a signed storage PUT. Storage consumes
// the synthetic body but withholds its response, so the worker cannot return
// to its generation check. Only PollLink + Wake may cancel this request.
func TestRelinkNotifyCancelsInflightHTTPPut(t *testing.T) {
	c, s := newRelinkSite(t)
	entered, canceled := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("storage method = %s, want PUT", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("read synthetic PUT: %v", err)
			return
		}
		close(entered)
		select {
		case <-r.Context().Done():
			if r.Context().Err() != context.Canceled {
				t.Errorf("storage context = %v", r.Context().Err())
			}
			close(canceled)
		case <-release:
		}
	}))
	t.Cleanup(storage.Close)
	t.Cleanup(func() { close(release) })
	s.raw.mu.Lock()
	s.raw.url = storage.URL
	s.raw.mu.Unlock()
	m, _ := relinkQueue(t, c)
	m.Start()
	notifyAwait(t, entered, "real storage PUT never arrived")
	relinkB(t, c, s, relinkOfficerUnknown)
	m.Wake()
	notifyAwait(t, canceled, "Wake did not cancel the in-flight HTTP storage request")
	m.Close() // worker completion barrier before checking no confirmation
	s.raw.mu.Lock()
	defer s.raw.mu.Unlock()
	if len(s.raw.confirmed) != 0 || s.raw.complete {
		t.Fatal("canceled storage PUT was confirmed")
	}
}
