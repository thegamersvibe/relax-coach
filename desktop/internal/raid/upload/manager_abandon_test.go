package upload

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func heldRawUpload(t *testing.T) (*Manager, *Client, *rawContractFake, RawInput, func()) {
	t.Helper()
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/storage/") {
			once.Do(func() { close(entered) })
			<-release
		}
		f.serve(w, r)
	})
	f.url = server.URL
	_ = c.saveToken(testToken)
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(func() { unblock(); m.Close() })
	in := rawInput(t, []byte("synthetic interrupted log\n"))
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("PUT did not start")
	}
	return m, c, f, in, unblock
}

func waitAbandoned(t *testing.T, f *rawContractFake) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for time.Now().Before(until) {
		f.mu.Lock()
		done := f.abandoned
		f.mu.Unlock()
		if done {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.Fatalf("raw upload not abandoned: %v", f.calls)
}

func TestManagerAbandonsAfterRepeatedRawFailure(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.confirmError = "unavailable"
	in := rawInput(t, []byte("failed synthetic log\n"))
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			m.Wake()
		}
		waitStatus(t, m, func(s Status) bool {
			f.mu.Lock()
			n := len(f.confirms)
			f.mu.Unlock()
			return !s.Busy && n >= (attempt+1)*3
		})
	}
	waitAbandoned(t, f)
	f.mu.Lock()
	calls := len(f.calls)
	f.mu.Unlock()
	m.Wake()
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != calls || f.starts != 3 || len(f.puts) != 1 {
		t.Fatalf("gave-up upload retried: %v", f.calls)
	}
}

func TestManagerAbandonsMissingSourceAfterInterruption(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.interrupt = 0
	in := rawInput(t, []byte("vanishing synthetic log\n"))
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.Message, "could not finish") })
	if err = os.Remove(in.Path); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	waitAbandoned(t, f)
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.Message, "unavailable") })
	f.mu.Lock()
	calls := len(f.calls)
	f.mu.Unlock()
	m.Wake()
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != calls {
		t.Fatal("gave-up source retried")
	}
}

func TestManagerAbandonsSupersededRaw(t *testing.T) {
	m, _, f, in, unblock := heldRawUpload(t)
	f.interrupt = 0
	next := rescoredInput(t, in)
	now := time.Now() // replacement is deliberately not ready to upload yet
	if err := os.Chtimes(next.Path, now, now); err != nil {
		t.Fatal(err)
	}
	if err := m.Enqueue(next); err != nil {
		t.Fatal(err)
	}
	unblock()
	waitAbandoned(t, f)
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 1 })
	if err := m.Enqueue(next); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.abandons != 1 {
		t.Fatalf("supersede abandoned %d times", f.abandons)
	}
}

func TestSupersedeCancelsActiveBehindStoppedJob(t *testing.T) {
	old := rawInput(t, []byte("active behind stopped\n"))
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	f := &rescoreTransport{testTransport: &testTransport{linked: true}}
	f.send = func(ctx context.Context, in RawInput) error {
		if string(in.Nights[0].Bytes) == string(old.Nights[0].Bytes) {
			started <- ctx
			<-release
		}
		return nil
	}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	defer close(release)
	state := m.state
	state.Jobs = []queued{{ID: "stopped", Input: rawInput(t, []byte("stopped\n")), Stopped: true}}
	if err = m.saveLocked(state); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(old); err != nil {
		t.Fatal(err)
	}
	m.Start()
	var active context.Context
	select {
	case active = <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	if err = m.Enqueue(rescoredInput(t, old)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-active.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("active non-head job was not cancelled")
	}
}

func TestManagerAbandonsOnSwitchOff(t *testing.T) {
	m, c, f, in, unblock := heldRawUpload(t)
	f.interrupt = 0
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	unblock()
	waitAbandoned(t, f)
	waitStatus(t, m, func(s Status) bool { return !s.Busy && !s.Enabled })
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	attempts := f.abandons
	calls := len(f.calls)
	f.mu.Unlock()
	if attempts != 1 {
		t.Fatalf("abandon calls = %d", attempts)
	}
	if err := c.UploadRaw(context.Background(), in); err == nil {
		t.Fatal("opted-out hash restarted")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != calls {
		t.Fatal("upload resumed after abandon")
	}
}
