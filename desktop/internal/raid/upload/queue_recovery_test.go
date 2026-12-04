package upload

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChangedHeadDoesNotBlockOtherLogs(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprint(missing), func(t *testing.T) {
			entered := make(chan struct{})
			f := &rescoreTransport{testTransport: &testTransport{linked: true}}
			f.send = func(ctx context.Context, in RawInput) error { close(entered); <-ctx.Done(); return ctx.Err() }
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			a := rawInput(t, []byte("first synthetic log\n"))
			b := rawInput(t, []byte("second synthetic log\n"))
			if err = m.Enqueue(a); err != nil {
				t.Fatal(err)
			}
			if err = m.Enqueue(b); err != nil {
				t.Fatal(err)
			}
			if missing {
				err = os.Remove(a.Path)
			} else {
				err = os.WriteFile(a.Path, []byte("first synthetic log\nmore\n"), 0600)
				past := time.Now().Add(-10 * time.Minute)
				_ = os.Chtimes(a.Path, past, past)
			}
			if err != nil {
				t.Fatal(err)
			}
			m.Start()
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatalf("head blocks queue: %+v %s", m.Status(), f.seen())
			}
			s := m.Status()
			if !strings.Contains(s.Message, "changed") && !strings.Contains(s.Message, "unavailable") {
				t.Fatal("retirement notice lost", s.Message)
			}
		})
	}
}

func TestStoppedSnapshotsCannotExhaustQueue(t *testing.T) {
	dir := t.TempDir()
	f := &testTransport{linked: true}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	state := m.state
	for i := 0; i < 20; i++ {
		state.Jobs = append(state.Jobs, queued{ID: fmt.Sprint(i), Input: rawInput(t, []byte(fmt.Sprintf("stopped %d\n", i))), Stopped: true})
	}
	if err = m.saveLocked(state); err != nil {
		t.Fatal(err)
	}
	m.Close()
	m, err = NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(rawInput(t, []byte("new ready log\n"))); err != nil {
		t.Fatal(err)
	}
	if len(m.state.Jobs) > 20 {
		t.Fatal("retired snapshots were not evicted")
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "raw") })
}
