package raidworker

import (
	"context"
	"io"
	"testing"
)

type cancelOnRead struct {
	cancel context.CancelFunc
	calls  int
}

func (r *cancelOnRead) Read(p []byte) (int, error) {
	r.calls++
	if r.calls > 1000 {
		return 0, io.EOF
	}
	for i := range p {
		p[i] = '~'
	}
	r.cancel()
	return len(p), nil
}
func TestAnalyzeCancelsEvenWhenDecoderEmitsNoEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &cancelOnRead{cancel: cancel}
	_, e := Analyze(ctx, r, rules(t))
	if e != ErrBudget || r.calls != 1 {
		t.Fatalf("ignored-row budget: error=%v reads=%d", e, r.calls)
	}
}
