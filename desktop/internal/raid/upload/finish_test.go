package upload

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type preparedTransport struct {
	*Client
	prepared *Prepared
}

func (t preparedTransport) UploadRaw(ctx context.Context, _ RawInput) error {
	return t.transfer(ctx, t.prepared, rawWire{t.Client})
}

func TestFinishProgressIsShownWhileJobRemainsQueued(t *testing.T) {
	in, p := twoParts(t)
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1, finishPartBudget: 1}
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
	_ = c.saveToken(testToken)
	m, err := NewManager(c.dir, preparedTransport{c, p})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	defer close(release)
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("finish retry not reached")
	}
	s := m.Status()
	if s.Message != "Verifying combat log: 1 of 2 parts (4 bytes)." || !s.Busy || s.Pending != 1 {
		t.Fatalf("progress lost: %+v", s)
	}
}

func manyPreparedParts(t *testing.T, n int) (RawInput, *Prepared) {
	t.Helper()
	chunks := make([][]byte, n)
	for i := range chunks {
		chunks[i] = []byte(fmt.Sprintf("synthetic part %d\n", i))
	}
	in := rawInput(t, bytes.Join(chunks, nil))
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	p.parts, p.Manifest.Parts = nil, nil
	for i, chunk := range chunks {
		gz := gzipBytes(t, chunk)
		path := filepath.Join(p.dir, fmt.Sprintf("finish-%d.gz", i))
		if err := os.WriteFile(path, gz, 0600); err != nil {
			t.Fatal(err)
		}
		p.parts = append(p.parts, path)
		p.Manifest.Parts = append(p.Manifest.Parts, fixturePartDigest(chunk, gz))
	}
	p.Manifest.PartCount = n
	p.Manifest.PartsDigest = orderedPartsDigest(p.Manifest.Parts)
	return in, p
}

func TestFinishProgressKeepsLongVerificationAlive(t *testing.T) {
	_, p := manyPreparedParts(t, 12)
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	c.backoff = time.Microsecond
	f.finishPartBudget = 1
	if err := c.transfer(context.Background(), p, rawWire{c}); err != nil {
		t.Fatal(err)
	}
	if !f.complete || f.finishes != 12 || f.starts != 1 || len(f.puts) != 12 {
		t.Fatalf("progress did not resume: %v", f.calls)
	}
}

func TestFinishRetryBoundGivesUpAndAbandons(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.finishYields = 100
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(rawInput(t, []byte("stalled finish\n"))); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitAbandoned(t, f)
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy })
	if !strings.Contains(s.Message, "retry limit") {
		t.Fatal(s.Message)
	}
	f.mu.Lock()
	count := len(f.calls)
	f.mu.Unlock()
	m.Wake()
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != count || f.finishes != 8 || f.abandons != 1 || f.starts != 1 || len(f.puts) != 1 {
		t.Fatalf("unbounded finish: %v", f.calls)
	}
}

func TestFinishRejectsMalformedProgressCounters(t *testing.T) {
	for _, progress := range []string{
		`{"verifiedParts":1,"totalParts":2}`,
		`{"verifiedParts":1,"totalParts":2,"verifiedRawBytes":"secret-provider-text"}`,
		`{"verifiedParts":-1,"totalParts":2,"verifiedRawBytes":0}`,
		`{"verifiedParts":3,"totalParts":2,"verifiedRawBytes":0}`,
		`{"verifiedParts":1,"totalParts":61,"verifiedRawBytes":0}`,
	} {
		recorder := httptest.NewRecorder()
		recorder.WriteHeader(503)
		_, _ = recorder.WriteString(`{"error":"try_again","retry":true,"message":"secret-provider-text","progress":` + progress + `}`)
		err := decodeResponse(recorder.Result(), nil)
		var refusal *Refusal
		if !AsRefusal(err, &refusal) || refusal.Progress != nil || strings.Contains(err.Error(), "secret-provider-text") {
			t.Fatalf("invalid progress retained: %+v", refusal)
		}
	}
}

func TestFinishRetryBackoff(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	c.backoff = 3 * time.Millisecond
	f.finishYields = 1
	if err := c.UploadRaw(context.Background(), rawInput(t, []byte("backoff\n"))); err != nil {
		t.Fatal(err)
	}
	if len(f.finishTimes) != 2 || f.finishTimes[1].Sub(f.finishTimes[0]) < 5*c.backoff {
		t.Fatal("finish had no backoff")
	}
}

func TestFinishRetryResumesWithoutRestartOrPUT(t *testing.T) {
	for _, omit := range []bool{false, true} {
		t.Run(map[bool]string{false: "progress", true: "busy-lease"}[omit], func(t *testing.T) {
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			f.finishYields = 4
			f.omitProgress = omit
			err := c.UploadRaw(context.Background(), rawInput(t, []byte("resumable finish synthetic\n")))
			if err != nil {
				t.Fatal(err)
			}
			if !f.complete || f.finishes != 5 || f.starts != 1 || len(f.puts) != 1 || len(f.confirms) != 1 {
				t.Fatalf("finish restarted transport: %v", f.calls)
			}
		})
	}
}
