package pipeline

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
)

// shippedConfig reads the shipped rules once per test run. No test edits those
// files; one that needs other rules loads its own.
var shippedConfig = sync.OnceValues(func() (*cfg.Config, error) { return cfg.Load("../../../../rules/raid") })

// testConfig is what cfg.Load returns for the shipped rules: the exported fields
// are the caller's own copy, and lookups keep answering from the loaded rules
// whatever a test edits (a plain Snapshot would answer from the edited copy).
func testConfig(t *testing.T) cfg.Config {
	t.Helper()
	loaded, err := shippedConfig()
	if err != nil {
		t.Fatal(err)
	}
	c, own := *loaded, loaded.Snapshot()
	to, from := reflect.ValueOf(&c).Elem(), reflect.ValueOf(own)
	for i := range to.NumField() {
		if to.Type().Field(i).IsExported() {
			to.Field(i).Set(from.Field(i))
		}
	}
	return c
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
