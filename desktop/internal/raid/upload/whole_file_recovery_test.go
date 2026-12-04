package upload

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWholeFileMismatchHTTP400OwnerRetryAfterReopen(t *testing.T) {
	in := rawInput(t, []byte("synthetic rejected attempt\n"))
	c, f := newRawContract(t)
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	f.rejectWholeFile = true
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitAbandoned(t, f)
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy })
	if s.Pending != 1 || !strings.Contains(s.Message, "owner may re-upload") || strings.Contains(s.Message, "uploaded and confirmed") {
		t.Fatalf("mismatch not a recoverable refusal: %+v", s)
	}
	m.Close()
	f.mu.Lock()
	badRejection := f.finishes != 1 || !f.mismatched || f.complete || f.abandons != 1
	oldKey := f.keys[0]
	f.rejectWholeFile = false
	f.mu.Unlock()
	if badRejection {
		t.Fatal("mismatch was retried or treated as complete")
	}
	c2, err := NewClient(c.base, c.dir)
	if err != nil {
		t.Fatal(err)
	}
	c2.backoff = time.Microsecond
	reopened, err := NewManager(c.dir, c2)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if len(reopened.state.Jobs) != 1 || !reopened.state.Jobs[0].Stopped || reopened.state.Jobs[0].RetryAfter.IsZero() {
		t.Fatal("attempt lost recoverable state on reopen")
	}
	if err = reopened.Retry(); err != nil {
		t.Fatal(err)
	}
	reopened.Start()
	waitStatus(t, reopened, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete || f.starts != 2 || len(f.puts) != 2 || f.keys[0] == oldKey || f.objects[oldKey] == nil {
		t.Fatalf("owner retry did not restart with fresh keys: %v", f.calls)
	}
	data, err := os.ReadFile(in.Path)
	if err != nil || sum(data) != f.manifest.RawHash {
		t.Fatal("source changed during recovery")
	}
}

func TestVerifyingStartBusyRepliesCloseAndResume(t *testing.T) {
	in, p := twoParts(t)
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1, finishYields: 100, omitProgress: true}
	seedVerifying(t, f, p)
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	holding := true
	var once sync.Once
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		hold := holding && r.URL.Path == "/api/raid-logs/upload/finish" && f.finishes == 12
		f.mu.Unlock()
		if hold {
			decodeBody(t, r, map[string]string{"rawHash": p.Manifest.RawHash})
			once.Do(func() { close(entered) })
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		f.serve(w, r)
	})
	f.url = server.URL
	c.backoff = time.Microsecond
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(c.dir, preparedTransport{c, p})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatalf("verifying start did not tolerate progress-free retries: %+v", m.Status())
	}
	if s := m.Status(); !s.Busy || s.Pending != 1 || !strings.Contains(s.Message, "Waiting for whole-file") {
		t.Fatalf("worker wait not shown: %+v", s)
	}
	m.Close()
	f.mu.Lock()
	f.finishYields = 0
	holding = false
	f.mu.Unlock()
	reopened, err := NewManager(c.dir, preparedTransport{c, p})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if len(reopened.state.Jobs) != 1 || reopened.state.Jobs[0].Stopped || reopened.state.Jobs[0].RawDone {
		t.Fatal("shutdown did not retain resumable worker wait")
	}
	reopened.Start()
	waitStatus(t, reopened, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete || f.abandons != 0 || len(f.puts) != 0 || len(f.confirms) != 0 {
		t.Fatalf("shutdown abandoned or resent parts: %v", f.calls)
	}
	data, err := os.ReadFile(filepath.Join(c.dir, "raw-"+p.Manifest.RawHash+".json"))
	var receipt rawSummary
	if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.Status != "complete" {
		t.Fatalf("missing final receipt: %+v / %v", receipt, err)
	}
}

func TestWholeFilePendingUsesOnlyExactOptionalValue(t *testing.T) {
	for _, field := range []string{``, `,"wholeFile":true`, `,"wholeFile":null`, `,"wholeFile":"verified"`, `,"wholeFile":{"pending":true}`, `,"wholeFilePending":true`} {
		p := decodeFinishProgress([]byte(`{"verifiedParts":1,"totalParts":1,"verifiedRawBytes":5` + field + `}`))
		if p == nil || p.WholeFile != "" || strings.Contains(p.text(), "Waiting") {
			t.Fatalf("unexpected optional field changed worker phase: %+v", p)
		}
	}
}

// A pending whole-file label accompanies partial checkpoints too. Only an exact
// complete prefix (or a validated verifying start) admits unbounded worker wait.
func TestWholeFilePendingDoesNotBypassInvalidCheckpoint(t *testing.T) {
	for _, counts := range []string{
		`"verifiedParts":2,"totalParts":2,"verifiedRawBytes":7`,
		`"verifiedParts":2,"totalParts":2`,
		`"verifiedParts":0,"totalParts":2,"verifiedRawBytes":0`,
	} {
		_, p := twoParts(t)
		calls := 0
		c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":"try_again","retry":true,"progress":{` + counts + `,"wholeFile":"pending"}}`))
		})
		if err := c.saveToken(testToken); err != nil {
			t.Fatal(err)
		}
		c.backoff = 0
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := c.finishRaw(ctx, p, rawWire{c}, false)
		cancel()
		if err != errFinishExhausted || calls != 8 {
			t.Fatalf("unverified counters bypassed limits: calls=%d error=%v", calls, err)
		}
	}
}
