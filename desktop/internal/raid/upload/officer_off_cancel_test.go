package upload

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
)

// officerOffClient is a real Client (with /me retries) linked to a test site
// whose /me answers come from answer, one call at a time. It counts every
// /me the site receives.
func officerOffClient(t *testing.T, backoff time.Duration, answer func(n int, w http.ResponseWriter, r *http.Request)) (*Manager, func() int) {
	t.Helper()
	var mu sync.Mutex
	calls := 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/companion/me" {
			t.Errorf("unexpected route %s", r.URL.Path)
			reply(w, 404, map[string]string{"error": "not_found"})
			return
		}
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		answer(n, w, r)
	})
	c.backoff = backoff
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := newManager(t.TempDir(), c, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	return m, func() int { mu.Lock(); defer mu.Unlock(); return calls }
}

type officerResult struct {
	ok  bool
	err error
}

// Off during an Officer /me retry backoff: the retry is never sent, and the
// call reports not-officer with errUploadsOff (#221 review, docs/raid/UPLOAD.md).
func TestOfficerOffDuringMeBackoffSendsNoRetry(t *testing.T) {
	first := make(chan struct{})
	m, calls := officerOffClient(t, 300*time.Millisecond, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			reply(w, 503, map[string]string{"error": "unavailable"})
			close(first)
			return
		}
		reply(w, 200, map[string]any{"role": "officer", "isOfficer": true})
	})
	done := make(chan officerResult, 1)
	go func() {
		ok, err := m.Officer(context.Background())
		done <- officerResult{ok, err}
	}()
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("first /me never arrived")
	}
	time.Sleep(50 * time.Millisecond) // the client is in its 300 ms backoff
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	var res officerResult
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Officer did not return after Off")
	}
	time.Sleep(600 * time.Millisecond) // past the backoff: a retry would have landed
	if n := calls(); n != 1 {
		t.Fatalf("/me requests = %d after Off during the backoff, want 1", n)
	}
	if res.ok || res.err == nil || res.err.Error() != "Uploads are off in Settings." {
		t.Fatalf("Officer = %v, %v; want false, Uploads are off in Settings.", res.ok, res.err)
	}
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("SiteOfficerNow granted while Off")
	}
}

// Off while an Officer /me is on the wire: the request is canceled at Off,
// and its answer (were it to land) is not applied as officer.
func TestOfficerOffCancelsMeInFlight(t *testing.T) {
	arrived := make(chan struct{})
	release := make(chan struct{})
	m, calls := officerOffClient(t, time.Millisecond, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			close(arrived)
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		reply(w, 200, map[string]any{"role": "officer", "isOfficer": true})
	})
	defer close(release)
	done := make(chan officerResult, 1)
	go func() {
		ok, err := m.Officer(context.Background())
		done <- officerResult{ok, err}
	}()
	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("/me never arrived")
	}
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	var res officerResult
	select {
	case res = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Off did not cancel the /me on the wire")
	}
	if res.ok || res.err == nil || res.err.Error() != "Uploads are off in Settings." {
		t.Fatalf("Officer = %v, %v; want false, Uploads are off in Settings.", res.ok, res.err)
	}
	if n := calls(); n != 1 {
		t.Fatalf("/me requests = %d, want 1", n)
	}
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("SiteOfficerNow granted while Off")
	}
}

// While On, a failed /me is still retried and the officer answer applies.
func TestOfficerOnStillRetriesMe(t *testing.T) {
	m, calls := officerOffClient(t, time.Millisecond, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			reply(w, 503, map[string]string{"error": "unavailable"})
			return
		}
		reply(w, 200, map[string]any{"role": "officer", "isOfficer": true})
	})
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("Officer = %v, %v; want true, nil", ok, err)
	}
	if n := calls(); n != 2 {
		t.Fatalf("/me requests = %d, want 2 (one retry)", n)
	}
	if !m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("a fresh officer answer did not grant")
	}
}
