package pipeline

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
)

func testConfig(t *testing.T) cfg.Config {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	return *c
}

// A zero Options is usable: a log with no runs builds nothing and no error.
func TestBuildZeroOptionsEmptyLog(t *testing.T) {
	nights, err := Build(bytes.NewReader(nil), nil, testConfig(t), Options{})
	if err != nil || len(nights) != 0 {
		t.Fatalf("nights=%d err=%v", len(nights), err)
	}
}

// The caller's log check runs before any decoding, and its refusal is returned as is.
func TestBuildCheckLogRefusesFirst(t *testing.T) {
	refused := errors.New("too large")
	raw := bytes.NewReader([]byte("not a combat log"))
	_, err := Build(raw, nil, testConfig(t), Options{CheckLog: func(r io.ReadSeeker) error {
		at, _ := r.Seek(0, io.SeekCurrent)
		if at != 0 {
			t.Fatalf("checked at offset %d", at)
		}
		return refused
	}})
	if !errors.Is(err, refused) {
		t.Fatalf("err=%v, want the check's refusal", err)
	}
	if at, _ := raw.Seek(0, io.SeekCurrent); at != 0 {
		t.Fatalf("log read to %d after a refusal", at)
	}
}

// Without a Comparison hook an officer path is reported on the page, not followed.
func TestBuilderWithoutComparison(t *testing.T) {
	b := &Builder{}
	if _, err := b.compare("officer.json", nil, fights.Run{}, cfg.Config{}); err == nil {
		t.Fatal("comparison without a hook succeeded")
	}
}
