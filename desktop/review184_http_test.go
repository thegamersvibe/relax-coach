package main

import (
	"net/http"
	"testing"
	"time"
)

// #184 (1), real HTTP client: a queued upload-only log; the worker's /me is
// paused; Upload log is clicked again for the same file (the newer /me answers
// officer/on, the enqueue is a duplicate); the older /me then returns a body
// the client cannot read. The superseded failure must not decide the pass: the
// raw log goes out without a manual Retry.
func TestUploadOnlyHTTPSupersededMalformedMe(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlySite(f, "officer", true)
	if _, err := raidUploadOnlyCall(b, path); err != nil {
		t.Fatal(err)
	}
	f.holdPath = "/api/companion/me"
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no worker /me")
	}
	if _, err := raidUploadOnlyCall(b, path); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(); !s.ServerScoring || s.Role != "officer" || s.Pending != 1 {
		t.Fatalf("control: newer /me not officer/on with one job: %+v", s)
	}
	f.mu.Lock()
	f.extension = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.URL.Path != "/api/companion/me" {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"role":`))
		return true
	}
	f.mu.Unlock()
	close(f.release)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !(m.Status().Pending == 0 && !m.Status().Busy) {
		time.Sleep(5 * time.Millisecond)
	}
	s := m.Status()
	puts := raidUploadOnlyCalls(f, "PUT /storage/raw/")
	if s.Pending != 0 || puts != 1 {
		t.Fatalf("role=%s on=%t pending=%d PUTs=%d message=%q", s.Role, s.ServerScoring, s.Pending, puts, s.Message)
	}
}
