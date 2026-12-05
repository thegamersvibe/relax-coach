package upload

import (
	"strings"
	"testing"
)

func TestPackOnlyRetriesDoNotConsumeAdmission(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.Close() }()
	m.Start()
	for i := 0; i < 20; i++ {
		if err := m.Enqueue(queuedPackInput(t)); err != nil {
			t.Fatal(err)
		}
		waitStatus(t, m, func(s Status) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return !s.Busy && f.packCalls == i+1
		})
	}
	m.Close()
	m, err = NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(rawInput(t, []byte("the next synthetic log\n"))); err != nil {
		t.Fatalf("pack retries blocked log 21: %v", err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(f.seen(), "raw") == 21 })
	if strings.Count(f.seen(), "night") != 21 || strings.Contains(f.seen(), "abandon") {
		t.Fatal("night/raw admission changed", f.seen())
	}
}
