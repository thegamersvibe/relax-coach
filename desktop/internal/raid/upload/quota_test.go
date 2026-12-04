package upload

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const expectedQuotaNotice = "The guild site's upload limit is reached for today; Relax Coach will try again later."

func TestQuotaBackoffGatesWholeQueueAndSurvivesRestart(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.quota = true
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(rawInput(t, []byte("first quota log\n"))); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.Message, "upload limit") })
	if s.Message != expectedQuotaNotice {
		t.Fatalf("quota notice = %q", s.Message)
	}
	data, err := os.ReadFile(filepath.Join(c.dir, "upload-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		QuotaUntil time.Time `json:"quotaUntil"`
	}
	if err = json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.QuotaUntil.Before(before.Add(6*time.Hour)) || saved.QuotaUntil.After(time.Now().Add(6*time.Hour)) {
		t.Fatalf("not a six-hour backoff: %s", saved.QuotaUntil)
	}
	f.mu.Lock()
	count := len(f.calls)
	f.mu.Unlock()
	m.Wake()
	if err = m.Enqueue(rawInput(t, []byte("second quota log\n"))); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	time.Sleep(50 * time.Millisecond)
	if m.Status().Message != expectedQuotaNotice {
		t.Fatal("enqueue lost quota notice")
	}
	m.Close()
	fresh, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	fresh.Start()
	fresh.Wake()
	time.Sleep(50 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != count {
		t.Fatalf("request during quota backoff: %v", f.calls)
	}
	if fresh.Status().Message != expectedQuotaNotice {
		t.Fatal("reopen lost quota notice")
	}
}

func TestQuotaBackoffEndsAtSixHours(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.quota = true
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	m.now = func() time.Time { return now }
	if err = m.Enqueue(rawInput(t, []byte("quota boundary log\n"))); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == expectedQuotaNotice })
	m.mu.Lock()
	until := m.state.QuotaUntil
	if until.Sub(now) != 6*time.Hour {
		t.Fatalf("backoff = %s", until.Sub(now))
	}
	now = until.Add(-time.Nanosecond)
	m.mu.Unlock()
	f.mu.Lock()
	f.quota = false
	count := len(f.calls)
	f.mu.Unlock()
	m.Wake()
	time.Sleep(40 * time.Millisecond)
	f.mu.Lock()
	same := len(f.calls) == count
	f.mu.Unlock()
	if !same {
		t.Fatal("backoff ended early")
	}
	m.mu.Lock()
	now = until
	m.mu.Unlock()
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete || f.starts != 1 || f.abandons != 0 {
		t.Fatalf("quota recovery failed: %v", f.calls)
	}
}

func TestQuotaRefusalHasPlainNoticeAndNoFastRetry(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.quota = true
	err := c.UploadRaw(context.Background(), rawInput(t, []byte("quota synthetic\n")))
	var refusal *Refusal
	if !AsRefusal(err, &refusal) || refusal.Status != 429 || refusal.Code != "quota_exceeded" || err.Error() != expectedQuotaNotice {
		t.Fatalf("quota mapping: %v", err)
	}
	if len(f.calls) != 1 || len(f.puts) != 0 {
		t.Fatalf("fast quota retry: %v", f.calls)
	}
}
