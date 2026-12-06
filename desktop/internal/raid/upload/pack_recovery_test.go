package upload

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPackDeferredBuildFailureDoesNotRepeatWithRawRetry(t *testing.T) {
	f := &rawPendingPackTransport{revisionTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	builds := 0
	m.SetPackBuilder(func(context.Context, RawInput, NightFile) ([]PackInput, error) {
		builds++
		return nil, errors.New("synthetic build failure")
	})
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(f.seen(), "raw") == 1 })
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(f.seen(), "raw") == 2 })
	if builds != 1 {
		t.Fatal("failed pack rebuilt on unrelated raw retry", builds)
	}
}

func TestPackContentRefusalRebuildsOnceThenStops(t *testing.T) {
	for _, code := range []string{"invalid_gzip", "part_hash_mismatch", "object_size_mismatch", "file_too_large", "decompressed_too_large"} {
		t.Run(code, func(t *testing.T) {
			f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 409, Code: code}}
			dir := t.TempDir()
			m, err := NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { m.Close() }()
			in := queuedPackInput(t)
			builds := 0
			if builder, ok := any(m).(interface {
				SetPackBuilder(func(context.Context, RawInput, NightFile) ([]PackInput, error))
			}); ok {
				builder.SetPackBuilder(func(_ context.Context, raw RawInput, n NightFile) ([]PackInput, error) {
					builds++
					if raw.Path != in.Path || nightKey(n) != nightKey(in.Nights[0]) {
						t.Error("rebuilt another snapshot")
					}
					return in.Nights[0].Packs, nil
				})
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.IsOfficer })
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "pack") })
			m.mu.Lock()
			if len(m.state.Jobs) != 0 {
				due := m.state.Jobs[0].RetryAfter
				m.now = func() time.Time { return due }
			}
			m.mu.Unlock()
			m.Wake()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			if builds != 1 || f.packCalls != 2 {
				t.Fatalf("builds=%d calls=%d; want one rebuild and two attempts", builds, f.packCalls)
			}
			if notice := m.Status().PackMessage; !strings.Contains(notice, code) || !strings.Contains(notice, "stopped after rebuilding") {
				t.Fatal("missing terminal content notice", notice)
			}
			m, err = NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
			if f.packCalls != 2 {
				t.Fatal("terminal pack retried after restart")
			}
		})
	}
}

func TestPackTransientRetriesExpireAfter24Hours(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.Close() }()
	start := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return start }
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "pack") })
	m.Close()
	m, err = NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return start.Add(24*time.Hour - time.Nanosecond) }
	m.Start()
	waitStatus(t, m, func(s Status) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return !s.Busy && f.packCalls == 2
	})
	m.mu.Lock()
	m.now = func() time.Time { return start.Add(24 * time.Hour) }
	m.mu.Unlock()
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if !strings.Contains(m.Status().PackMessage, "24 hours") {
		t.Fatal("missing expiry notice", m.Status())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.packCalls != 2 {
		t.Fatal("pack sent at or beyond 24-hour limit", f.packCalls)
	}
}
