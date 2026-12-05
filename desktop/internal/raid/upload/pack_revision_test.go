package upload

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

type revisionTransport struct {
	packTransport
	revisions []string
}

func (f *revisionTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	var h struct{ Revision string }
	if err := json.Unmarshal(n.Bytes, &h); err != nil {
		return NightResult{}, err
	}
	f.mu.Lock()
	f.revisions = append(f.revisions, h.Revision)
	f.mu.Unlock()
	return f.packTransport.UploadNight(ctx, n)
}

func revisionInput(t *testing.T, base RawInput, revision string) RawInput {
	t.Helper()
	in := queuedPackInput(t)
	in.Path = base.Path
	var h map[string]any
	if err := json.Unmarshal(in.Nights[0].Bytes, &h); err != nil {
		t.Fatal(err)
	}
	h["Revision"] = revision
	in.Nights[0].Bytes, _ = json.Marshal(h)
	return in
}

type heldPackTransport struct {
	revisionTransport
	entered, release chan struct{}
}

func (f *heldPackTransport) UploadPack(ctx context.Context, p PackInput) error {
	f.mu.Lock()
	first := f.packCalls == 0
	f.mu.Unlock()
	if first {
		close(f.entered)
		select {
		case <-f.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return f.packTransport.UploadPack(ctx, p)
}

func TestPackRescoreDuringAttemptDoesNotKeepOldBackoff(t *testing.T) {
	f := &heldPackTransport{revisionTransport: revisionTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}}, entered: make(chan struct{}), release: make(chan struct{})}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	base := queuedPackInput(t)
	if err = m.Enqueue(revisionInput(t, base, "A")); err != nil {
		t.Fatal(err)
	}
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(time.Second):
		t.Fatal("old pack never entered")
	}
	if err = m.Enqueue(revisionInput(t, base, "B")); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	waitStatus(t, m, func(s Status) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return !s.Busy && len(f.revisions) == 2 && f.packCalls == 2
	})
	if got := f.seen(); got != "night,raw,pack,night,pack" {
		t.Fatal(got)
	}
}

type rawPendingPackTransport struct{ revisionTransport }

func (f *rawPendingPackTransport) UploadRaw(context.Context, RawInput) error {
	f.add("raw")
	return &Refusal{Status: 503, Code: "unavailable"}
}

func TestPackRescoreRetriesPreviouslyFailedRevision(t *testing.T) {
	f := &rawPendingPackTransport{revisionTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 409, Code: "revision_mismatch"}}}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
	base := queuedPackInput(t)
	for i, revision := range []string{"A", "B", "A"} {
		if err = m.Enqueue(revisionInput(t, base, revision)); err != nil {
			t.Fatal(err)
		}
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(f.seen(), "raw") == i+1 })
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !reflect.DeepEqual(f.revisions, []string{"A", "B", "A"}) || f.packCalls != 3 {
		t.Fatalf("revisions=%v pack calls=%d; want A B A and three packs", f.revisions, f.packCalls)
	}
}

func TestPackRescoreSupersedesRetryImmediately(t *testing.T) {
	f := &revisionTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	base := queuedPackInput(t)
	if err = m.Enqueue(revisionInput(t, base, "A")); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "pack") })
	m.mu.Lock()
	if !m.state.Jobs[0].RetryAfter.After(m.now()) {
		t.Fatal("test never entered pack backoff")
	}
	m.mu.Unlock()
	if err = m.Enqueue(revisionInput(t, base, "B")); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(s Status) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return !s.Busy && len(f.revisions) == 2 && f.packCalls == 2
	})
	if got := f.seen(); got != "night,raw,pack,night,pack" {
		t.Fatal("new night/pack did not supersede retry", got)
	}
}

func TestPackQueueLatestAcceptedNightABA(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		t.Run(map[bool]string{false: "running", true: "reopened"}[reopen], func(t *testing.T) {
			f := &revisionTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}}
			dir := t.TempDir()
			m, err := NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { m.Close() }()
			base := queuedPackInput(t)
			for i, revision := range []string{"A", "B", "A"} {
				if reopen && i == 2 {
					m.Close()
					m, err = NewManager(dir, f)
					if err != nil {
						t.Fatal(err)
					}
				}
				if err = m.Enqueue(revisionInput(t, base, revision)); err != nil {
					t.Fatal(err)
				}
				m.mu.Lock()
				due := m.state.Jobs[0].RetryAfter
				if due.After(m.now()) {
					m.now = func() time.Time { return due }
				}
				m.mu.Unlock()
				m.Start()
				m.Wake()
				waitStatus(t, m, func(s Status) bool {
					f.mu.Lock()
					defer f.mu.Unlock()
					return !s.Busy && f.packCalls >= i+1
				})
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if !reflect.DeepEqual(f.revisions, []string{"A", "B", "A"}) {
				t.Fatalf("accepted revisions = %v; want A B A", f.revisions)
			}
			if strings.Count(strings.Join(f.calls, ","), "raw") != 1 {
				t.Fatal("re-score repeated raw upload", f.calls)
			}
		})
	}
}
