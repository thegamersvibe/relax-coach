package upload

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Regression for both closing reviews: a stuck whole-file worker must not
// monopolize the manager. Exercise a night-only job and a different raw log.
func TestVerifyingPendingYieldsToNightAndRawJobs(t *testing.T) {
	first := rawInput(t, []byte("Invented pending whole-file log\n"))
	nightOnly := rawInput(t, []byte("Invented independent night\n"))
	third := rawInput(t, []byte("Invented independent raw log\n"))
	_, source, _, err := metadata(first.Nights)
	if err != nil {
		t.Fatal(err)
	}
	f1 := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	f3 := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	var polls atomic.Int32
	var verified, nightPublished atomic.Bool
	var origin string
	var nightMu sync.Mutex
	var nightBody []byte
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			reply(w, 200, map[string]any{"path": "night-files/invented.json.gz", "ticket": "invented-ticket", "signedUrl": origin + "/night-storage", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
			return
		case "/night-storage":
			z, e := gzip.NewReader(r.Body)
			if e != nil {
				t.Error(e)
				return
			}
			nightMu.Lock()
			nightBody, e = io.ReadAll(z)
			nightMu.Unlock()
			if e != nil {
				t.Error(e)
			}
			_ = z.Close()
			reply(w, 200, map[string]any{})
			return
		case "/api/raid-nights/confirm":
			nightMu.Lock()
			if bytes.Equal(nightBody, nightOnly.Nights[0].Bytes) {
				nightPublished.Store(true)
			}
			nightMu.Unlock()
			reply(w, 200, map[string]any{"ok": true, "id": "invented-night", "action": "insert"})
			return
		}
		body, e := io.ReadAll(r.Body)
		if e != nil {
			t.Error(e)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		firstRoute := strings.Contains(r.URL.Path, source.SHA256) || bytes.Contains(body, []byte(source.SHA256))
		if firstRoute && r.URL.Path == "/api/raid-logs/upload/finish" {
			polls.Add(1)
			if !verified.Load() {
				f1.mu.Lock()
				parts, rawBytes := f1.manifest.PartCount, f1.manifest.RawBytes
				f1.mu.Unlock()
				reply(w, 503, map[string]any{"error": "try_again", "retry": true, "progress": map[string]any{"verifiedParts": parts, "totalParts": parts, "verifiedRawBytes": rawBytes, "wholeFile": "pending"}})
				return
			}
		}
		if firstRoute {
			f1.serve(w, r)
		} else {
			f3.serve(w, r)
		}
	})
	origin = server.URL
	f1.url, f3.url = origin, origin
	c.backoff = time.Second
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.Close() }()
	m.now = func() time.Time { return time.Unix(0, clock.Load()) }
	for _, in := range []RawInput{first, nightOnly, third} {
		if err := m.Enqueue(in); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	saved := m.state
	saved.Jobs[1].RawDone = true // independent outstanding night publication
	err = m.saveLocked(saved)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 1 })
	f3.mu.Lock()
	thirdDone := f3.complete
	f3.mu.Unlock()
	if !nightPublished.Load() || !thirdDone || polls.Load() != 1 {
		t.Fatalf("pending head blocked successors: night=%t raw=%t polls=%d", nightPublished.Load(), thirdDone, polls.Load())
	}
	readJob := func() queued {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(c.dir, "upload-state.json"))
		var state uploadState
		if err != nil || json.Unmarshal(data, &state) != nil || len(state.Jobs) != 1 {
			t.Fatal("pending job not durable", err)
		}
		job := state.Jobs[0]
		if job.Stopped || job.RawDone || job.Failures != 0 || len(state.Abandon) != 0 {
			t.Fatalf("wait consumed failure budget: %+v", job)
		}
		return job
	}
	for poll := 1; poll <= 7; poll++ {
		job := readJob()
		if got := job.RetryAfter.Sub(m.now()); got != recoveryDelay(poll) {
			t.Fatalf("poll %d delay=%s", poll, got)
		}
		if poll == 1 {
			m.Close()
			c, err = NewClient(origin, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			m, err = NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			m.now = func() time.Time { return time.Unix(0, clock.Load()) }
			m.Start()
		}
		clock.Store(job.RetryAfter.Add(-time.Nanosecond).UnixNano())
		m.Wake()
		time.Sleep(10 * time.Millisecond)
		if polls.Load() != int32(poll) {
			t.Fatal("wake/reopen bypassed persisted poll deadline")
		}
		clock.Store(job.RetryAfter.UnixNano())
		if poll == 7 {
			verified.Store(true)
		}
		m.Wake()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && polls.Load() == int32(poll+1) })
	}
	if m.Status().Pending != 0 {
		t.Fatal("verified job did not complete")
	}
	f1.mu.Lock()
	defer f1.mu.Unlock()
	if !f1.complete || f1.starts != 1 || len(f1.puts) != 1 || len(f1.confirms) != 1 || f1.abandons != 0 {
		t.Fatalf("poll resent/restarted raw: %v", f1.calls)
	}
	data, err := os.ReadFile(first.Path)
	if err != nil || sum(data) != source.SHA256 {
		t.Fatal("source bytes changed", err)
	}
	t.Log(fmt.Sprintf("night and raw completed while first pending; %d polls, durable capped schedule, one start/PUT/confirm", polls.Load()))
}
