package upload

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestR2OpinionGatewayMIMERecovery(t *testing.T) {
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	var meCalls atomic.Int32
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/companion/me" && meCalls.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(503)
			_, _ = io.WriteString(w, "<html>temporary gateway outage</html>")
			return
		}
		f.serve(w, r)
	})
	f.url = server.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Enqueue(rawInput(t, []byte("Invented gateway recovery log\n"))); err != nil {
		t.Fatal(err)
	}
	m.Start()
	until := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(until) {
		f.mu.Lock()
		complete := f.complete
		f.mu.Unlock()
		if complete && m.Status().Pending == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	complete, starts := f.complete, f.starts
	f.mu.Unlock()
	t.Logf("gateway recover: me=%d starts=%d complete=%t pending=%d status=%q", meCalls.Load(), starts, complete, m.Status().Pending, m.Status().Message)
	if !complete {
		t.Errorf("transient non-JSON 503 prevented automatic recovery")
	}
}

func TestR2OpinionNightGatewayKeepsRetry(t *testing.T) {
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	var confirms atomic.Int32
	var published atomic.Bool
	var origin string
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/companion/me":
			reply(w, 200, map[string]any{"role": "officer", "isOfficer": true})
		case "/api/raid-nights/upload-url":
			reply(w, 200, map[string]any{"path": "night-files/invented-gateway.json.gz", "ticket": "invented-ticket", "signedUrl": origin + "/night-storage", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
		case "/night-storage":
			_, _ = io.Copy(io.Discard, r.Body)
			reply(w, 200, map[string]any{})
		case "/api/raid-nights/confirm":
			if confirms.Add(1) == 1 {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(503)
				_, _ = io.WriteString(w, "<html>temporary gateway outage</html>")
				return
			}
			published.Store(true)
			reply(w, 200, map[string]any{"ok": true, "id": "invented-night", "action": "insert"})
		default:
			f.serve(w, r)
		}
	})
	origin = server.URL
	f.url = origin
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Enqueue(rawInput(t, []byte("Invented night gateway log\n"))); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool {
		f.mu.Lock()
		complete := f.complete
		f.mu.Unlock()
		return !s.Busy && complete
	})
	pendingBeforeWake := m.Status().Pending
	if pendingBeforeWake != 1 {
		t.Fatal("transient night refusal dropped unfinished publication")
	}
	m.Wake()
	time.Sleep(200 * time.Millisecond)
	t.Logf("night gateway: retained=%d confirms=%d published=%t pending=%d", pendingBeforeWake, confirms.Load(), published.Load(), m.Status().Pending)
	if !published.Load() {
		t.Error("transient night 503 lost the durable night job")
	}
}

// Exhaust the immediate control retries, then let the real one-minute worker
// timer recover without a Wake or owner action.
func TestGatewayMIMEKeepsWorkerRetryTimer(t *testing.T) {
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	var meCalls atomic.Int32
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/companion/me" && meCalls.Add(1) <= 3 {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "<html>temporary gateway outage</html>")
			return
		}
		f.serve(w, r)
	})
	f.url = server.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Enqueue(rawInput(t, []byte("Invented worker timer log\n"))); err != nil {
		t.Fatal(err)
	}
	before := m.Status().Revision
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Revision > before && !s.Busy })
	if meCalls.Load() != 3 || s.Pending != 1 {
		t.Fatalf("transient failure did not retain retries/queue: calls=%d status=%+v", meCalls.Load(), s)
	}
	until := time.Now().Add(75 * time.Second)
	for time.Now().Before(until) {
		f.mu.Lock()
		complete := f.complete
		f.mu.Unlock()
		if complete && m.Status().Pending == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("worker did not recover automatically after the gateway outage", m.Status())
}
