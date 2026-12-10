package raidworker

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// A request cut short by the run budget is the budget, not a transfer fault:
// the night's journal reason (and so its backoff) is budget_exhausted.
func TestMergeLateTimeoutIsBudgetExhausted(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	c := pipelineMergeConfig(t, f)
	c.Budget = 3 * time.Second
	if c.RequestTimeout <= c.Budget {
		t.Fatalf("request timeout %v must outlast the budget %v", c.RequestTimeout, c.Budget)
	}
	var built atomic.Bool
	withBuilder(t, func(r io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		ns, err := pipeline.Build(r, prep, conf, o)
		built.Store(err == nil)
		return ns, err
	})
	// The fresh originals read after the pack is built hangs until the run
	// budget's deadline cancels it.
	f.stallOriginals = built.Load
	s, err := Run(context.Background(), c, io.Discard)
	f.mu.Lock()
	stalled := f.stalled
	f.mu.Unlock()
	if !stalled {
		t.Fatal("the run never reached the fresh originals read")
	}
	requireNothingPublished(t, f, s, err, ErrBudget)
}
