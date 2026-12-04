package upload

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func rescoredInput(t *testing.T, previous RawInput) RawInput {
	t.Helper()
	raw := []byte("a new scored source\n")
	next := rawInput(t, raw)
	next.Path = previous.Path
	if err := os.WriteFile(next.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	quiet := time.Now().Add(-QuietPeriod - time.Minute)
	if err := os.Chtimes(next.Path, quiet, quiet); err != nil {
		t.Fatal(err)
	}
	return next
}

func TestRescoreReplacesStaleQueuedSourceAndPersists(t *testing.T) {
	dir := t.TempDir()
	f := &testTransport{linked: true}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	old := rawInput(t, []byte("old\n"))
	if err = m.Enqueue(old); err != nil {
		t.Fatal(err)
	}
	next := rescoredInput(t, old)
	before, _ := os.ReadFile(next.Path)
	if err = m.Enqueue(next); err != nil {
		t.Fatal(err)
	}
	if m.Status().Pending != 1 {
		m.Close()
		t.Fatal("stale source still blocks its replacement")
	}
	m.Close()
	m, err = NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 })
	if f.seen() != "me,night,raw" {
		t.Fatal(f.seen())
	}
	after, err := os.ReadFile(next.Path)
	if err != nil || sum(before) != sum(after) {
		t.Fatal("source changed by upload")
	}
}

type rescoreTransport struct {
	*testTransport
	send func(context.Context, RawInput) error
}

func (f *rescoreTransport) UploadRaw(ctx context.Context, in RawInput) error { return f.send(ctx, in) }

func TestLateOldCompletionCannotDropRescoredSource(t *testing.T) {
	old := rawInput(t, []byte("old\n"))
	_, oldSource, _, _ := metadata(old.Nights)
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	f := &rescoreTransport{testTransport: &testTransport{linked: true}}
	f.send = func(ctx context.Context, in RawInput) error {
		_, source, _, _ := metadata(in.Nights)
		if source == oldSource {
			started <- ctx
			<-release // response already committed, even if local cancellation wins
			f.add("old complete")
		} else {
			f.add("new complete")
		}
		return nil
	}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	defer finish()
	if err = m.Enqueue(old); err != nil {
		t.Fatal(err)
	}
	m.Start()
	var oldContext context.Context
	select {
	case oldContext = <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old source did not start")
	}
	if err = m.Enqueue(rescoredInput(t, old)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-oldContext.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("superseded upload not cancelled")
	}
	if m.Status().Pending != 1 {
		t.Fatal("replacement not exclusive")
	}
	finish()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
	if !strings.Contains(f.seen(), "new complete") {
		t.Fatal("late old completion removed the new job: " + f.seen())
	}
}
