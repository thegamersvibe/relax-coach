package upload

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func queueWithFailures(t *testing.T, c *Client, p *Prepared, in RawInput) *Manager {
	t.Helper()
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, preparedTransport{c, p})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s := m.state
	s.Jobs[0].Failures = 2
	err = m.saveLocked(s)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func savedFailures(t *testing.T, m *Manager) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(m.dir, "upload-state.json"))
	var state uploadState
	if err != nil || json.Unmarshal(data, &state) != nil || len(state.Jobs) != 1 {
		t.Fatal("missing durable pending job", err)
	}
	if state.Jobs[0].Stopped || len(state.Abandon) != 0 {
		t.Fatal("progressing job was retired")
	}
	return state.Jobs[0].Failures
}

func TestConfirmedPartResetsConsecutiveFailures(t *testing.T) {
	in, p := manyPreparedParts(t, 4)
	c, f := newRawContract(t)
	m := queueWithFailures(t, c, p, in)
	for part := 1; part < 4; part++ {
		f.mu.Lock()
		f.interrupt, f.interrupted = part, false
		f.mu.Unlock()
		before := m.Status().Revision
		if part == 1 {
			m.Start()
		} else {
			m.Wake()
		}
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Revision > before })
		if failures := savedFailures(t, m); failures != 1 {
			t.Fatalf("failure-success-failure retained %d failures", failures)
		}
		f.mu.Lock()
		confirmed, abandoned := len(f.confirmed), f.abandons
		f.mu.Unlock()
		if confirmed != part || abandoned != 0 {
			t.Fatalf("confirmed=%d abandon=%d", confirmed, abandoned)
		}
	}
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
}

func TestFinishAdvanceResetsConsecutiveFailures(t *testing.T) {
	in, p := twoParts(t)
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1, finishPartBudget: 1}
	seedVerifying(t, f, p)
	f.verifying, f.finishVerified = false, 0 // pending start, then a new finish checkpoint
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		hold := r.URL.Path == "/api/raid-logs/upload/finish" && f.finishes == 1
		f.mu.Unlock()
		if hold {
			once.Do(func() { close(entered) })
			<-release
		}
		f.serve(w, r)
	})
	f.url = server.URL
	m := queueWithFailures(t, c, p, in)
	defer close(release)
	m.Start()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("finish did not reach advancing checkpoint")
	}
	if failures := savedFailures(t, m); failures != 0 {
		t.Fatalf("finish progress retained %d failures", failures)
	}
}

func TestCompletedStartResetsFailuresWithNightPending(t *testing.T) {
	in, p := twoParts(t)
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	seedVerifying(t, f, p)
	f.complete = true
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/raid-nights/upload-url" {
			reply(w, 503, map[string]string{"error": "try_again"})
			return
		}
		f.serve(w, r)
	})
	f.url = server.URL
	m := queueWithFailures(t, c, p, in)
	before := m.Status().Revision
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Revision > before })
	if failures := savedFailures(t, m); failures != 0 {
		t.Fatalf("completed start retained %d failures", failures)
	}
}
