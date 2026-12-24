package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type testTransport struct {
	mu        sync.Mutex
	linked    bool
	calls     []string
	nightErr  error
	hold      chan struct{}
	entered   chan struct{}
	abandoned chan struct{}
	site      bool // /me's serverScoring
}

func (f *testTransport) Linked() bool { return f.linked }
func (f *testTransport) add(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

// reset clears the recorded calls under the lock: the manager loop may be
// recording a call at the same moment.
func (f *testTransport) reset() { f.mu.Lock(); f.calls = nil; f.mu.Unlock() }
func (f *testTransport) Me(ctx context.Context) (Identity, error) {
	f.add("me")
	return Identity{Role: "member", IsOfficer: false, ServerScoring: f.site, ServerScoringOff: !f.site}, nil
}
func (f *testTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	f.add("night")
	f.mu.Lock()
	defer f.mu.Unlock()
	return NightResult{OK: f.nightErr == nil, Action: "insert"}, f.nightErr
}
func (f *testTransport) UploadRaw(ctx context.Context, in RawInput) error {
	f.add("raw")
	if f.entered != nil {
		close(f.entered)
	}
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
func (f *testTransport) AbandonRaw(context.Context, string) error {
	f.add("abandon")
	if f.abandoned != nil {
		select {
		case f.abandoned <- struct{}{}:
		default:
		}
	}
	return nil
}
func (f *testTransport) seen() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}

// waitStatus waits for a status that passes check. Many checks also look at the
// calls made so far. A pass that starts between reading the status and looking
// at the calls would pair an old idle status with a new call, so the status is
// read once more: the newer one is returned, and a pass that is running now is
// waited for.
func waitStatus(t *testing.T, m *Manager, check func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := m.Status(); check(s) {
			now := m.Status()
			if check(now) {
				return now
			}
			if s.Busy || !now.Busy {
				return s
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("status did not settle: %+v", m.Status())
	return Status{}
}
func TestTransientNightFailureKeepsQueueAfterRawConfirmation(t *testing.T) {
	f := &testTransport{linked: true, nightErr: &Refusal{Status: 503, Code: "try_again"}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
		t.Fatal(err)
	}
	before := m.Status().Revision
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Revision > before && !s.Busy })
	if s.Pending != 1 || s.Role != "member" || !strings.Contains(f.seen(), "night,raw") {
		t.Fatalf("night retry lost after raw confirmation: %+v %s", s, f.seen())
	}
	f.mu.Lock()
	f.nightErr = nil
	f.mu.Unlock()
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && strings.Contains(s.Message, "Raw combat log uploaded") })
}

func TestMemberDefaultsNoticeOnceAndRefusedNightDoesNotBlockRaw(t *testing.T) {
	dir := t.TempDir()
	f := &testTransport{linked: true, nightErr: &Refusal{Status: 403, Code: "forbidden"}}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !m.Status().Enabled {
		t.Fatal("linked member default off")
	}
	note, err := m.TakeNotice()
	if err != nil || note != NoticeText {
		t.Fatalf("first notice %q %v", note, err)
	}
	if second, _ := m.TakeNotice(); second != "" {
		t.Fatal("notice repeated")
	}
	other, err := NewManager(dir, &testTransport{linked: true})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if note, _ := other.TakeNotice(); note != "" {
		t.Fatal("notice not persisted")
	}
	m.Start()
	if err := m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
		t.Fatal(err)
	}
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && strings.Contains(s.Message, "Raw combat log uploaded") })
	if !strings.Contains(s.Message, "does not allow") || !strings.Contains(f.seen(), "night,raw") {
		t.Fatalf("lost refusal or raw blocked: %+v calls=%s", s, f.seen())
	}
	if s.Role != "member" || s.IsOfficer {
		t.Fatal("identity not shown", s)
	}
}
func TestOffAndUnlinkedMakeNoCalls(t *testing.T) {
	for _, linked := range []bool{true, false} {
		t.Run(map[bool]string{true: "off", false: "unlinked"}[linked], func(t *testing.T) {
			f := &testTransport{linked: linked}
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if linked {
				if err = m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			m.Start()
			_ = m.Enqueue(rawInput(t, []byte("synthetic\n")))
			time.Sleep(30 * time.Millisecond)
			if f.seen() != "" {
				t.Fatal("made calls", f.seen())
			}
		})
	}
}
func TestOffCancelsActiveUploadAndKeepsQueue(t *testing.T) {
	f := &testTransport{linked: true, hold: make(chan struct{}), entered: make(chan struct{}), abandoned: make(chan struct{}, 1)}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	if err = m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("not uploading")
	}
	beforeOff := f.seen()
	if err = m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(s Status) bool { return !s.Busy && !s.Enabled })
	select {
	case <-f.abandoned:
	case <-time.After(3 * time.Second):
		t.Fatal("opt-out cleanup did not finish")
	}
	if got := f.seen(); got != beforeOff+",abandon" {
		t.Fatalf("off allowed more than its one cleanup: %s -> %s", beforeOff, got)
	}
	if m.Status().Pending != 1 {
		t.Fatal("cancelled upload lost queue")
	}
	snapshot := f.seen()
	time.Sleep(30 * time.Millisecond)
	if f.seen() != snapshot {
		t.Fatal("off still sends")
	}
}
func TestQueueSurvivesRestartAndNoNightIsNotQueued(t *testing.T) {
	dir := t.TempDir()
	f := &testTransport{linked: true}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	in := rawInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(RawInput{Path: in.Path}); err == nil {
		t.Fatal("missing night queued")
	}
	m.Close()
	next, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if next.Status().Pending != 1 {
		t.Fatal("pending queue lost")
	}
	next.Start()
	waitStatus(t, next, func(s Status) bool { return s.Pending == 0 && strings.Contains(s.Message, "Raw combat log uploaded") })
	if err = next.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	again, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.Status().Enabled {
		t.Fatal("off not persisted")
	}
	b, _ := json.Marshal(next.Status())
	if strings.Contains(string(b), testToken) || strings.Contains(string(b), filepath.Dir(in.Path)) {
		t.Fatal("private state in status")
	}
}
func TestManagerWaitsForQuietLogBeforeAnyUpload(t *testing.T) {
	f := &testTransport{linked: true}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := rawInput(t, []byte("synthetic\n"))
	now := time.Now()
	if err = os.Chtimes(in.Path, now, now); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	before := m.Status().Revision
	m.Start()
	waitStatus(t, m, func(s Status) bool {
		return s.Revision > before && !s.Busy && strings.Contains(s.Message, "five minutes")
	})
	if strings.Contains(f.seen(), "night") || strings.Contains(f.seen(), "raw") {
		t.Fatal("uploaded active log", f.seen())
	}
}

func TestManagerRejectsBrokenState(t *testing.T) {
	dir := t.TempDir()
	if err := privateWrite(dir, "upload-state.json", []byte(`{"enabled":"not a boolean"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewManager(dir, &testTransport{}); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal("bad state did not fail closed")
	}
}
