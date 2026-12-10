package raidworker

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// seedFailure leaves a due journal entry for the night, as an earlier run
// would have: this run's failure is then attempt n+1.
func seedFailure(t *testing.T, c Config, id string, reason error, attempts int) NightFailure {
	t.Helper()
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	f := NightFailure{NightID: id, Reason: reason.Error(), Attempts: attempts, NextRetry: time.Now().UTC().Add(-time.Second).Truncate(time.Second)}
	st.failures[id] = f
	if err := st.saveFailures(); err != nil {
		t.Fatal(err)
	}
	return f
}

func storedFailure(t *testing.T, c Config, id string) NightFailure {
	t.Helper()
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	f, ok := st.failures[id]
	if !ok {
		t.Fatal("the night's journal entry is gone")
	}
	return f
}

func withWorkCleanup(t *testing.T, remove func(string) error) {
	t.Helper()
	old := removeWork
	removeWork = remove
	t.Cleanup(func() { removeWork = old })
}

func publishedPackError(text string) func([]pipeline.Night) []pipeline.Night {
	return func(ns []pipeline.Night) []pipeline.Night {
		for i := range ns {
			if ns[i].Status == pipeline.StatusPublished {
				ns[i].PackError = text
			}
		}
		return ns
	}
}

// A deterministic refusal keeps its own reason and its day cap when the run
// ends after it was returned, while the merge removes its work dir: by the
// budget's deadline, or by a shutdown (the parent canceled, as SIGTERM does).
func TestMergeRefusalKeepsReasonWhenRunEndsDuringCleanup(t *testing.T) {
	refusals := []struct {
		name string
		want error
		edit func([]pipeline.Night) []pipeline.Night
	}{
		{"pack_limit", ErrPackLimit, publishedPackError(upload.ErrPackLimit.Error())},
		{"pack_build", ErrPackBuild, publishedPackError("Browse pack not built: synthetic. Night and raw uploads are kept.")},
		{"pipeline_night", ErrPipelineNight, func(ns []pipeline.Night) []pipeline.Night { return append(ns, ns...) }},
	}
	for _, r := range refusals {
		for _, end := range []error{context.DeadlineExceeded, context.Canceled} {
			t.Run(r.name+"/"+map[error]string{context.DeadlineExceeded: "deadline", context.Canceled: "cancel"}[end], func(t *testing.T) {
				f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
				c := pipelineMergeConfig(t, f)
				c.Budget = 3 * time.Second
				seeded := seedFailure(t, c, f.night, r.want, 20)
				parent, cancel := context.WithCancel(context.Background())
				defer cancel()
				var run context.Context
				withBuilder(t, func(rd io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
					ns, err := pipeline.Build(rd, prep, conf, o)
					if err != nil {
						t.Fatal(err)
					}
					run = rd.(guardedFile).ctx
					return r.edit(ns), nil
				})
				var ended time.Time
				withWorkCleanup(t, func(path string) error {
					if run == nil || run.Err() != nil {
						t.Fatalf("the refusal must return before the run ends (built=%t)", run != nil)
					}
					if end == context.Canceled {
						cancel()
					}
					<-run.Done() // the run ends during the deferred cleanup
					ended = time.Now()
					return os.RemoveAll(path)
				})
				s, err := Run(parent, c, io.Discard)
				after := time.Now()
				if run == nil || !errors.Is(run.Err(), end) {
					t.Fatalf("the run did not end by %v during cleanup", end)
				}
				starts, puts, _ := f.published()
				if err == nil || starts != 0 || puts != 0 || s.Merged != 0 {
					t.Fatalf("want a failed run with nothing uploaded; got %v starts=%d puts=%d merged=%d", err, starts, puts, s.Merged)
				}
				got := storedFailure(t, c, f.night)
				if len(s.Failures) != 1 || s.Failures[0].Reason != r.want.Error() || got.Reason != r.want.Error() || got.Attempts != seeded.Attempts+1 {
					t.Fatalf("journal: got %+v (summary %+v), want %s at attempt %d", got, s.Failures, r.want, seeded.Attempts+1)
				}
				if got.NextRetry.Before(ended.Add(24*time.Hour)) || got.NextRetry.After(after.Add(24*time.Hour)) {
					t.Fatalf("next retry in %s, want the 24h cap", got.NextRetry.Sub(ended))
				}
			})
		}
	}
}

// A shutdown (the parent context canceled, as SIGTERM does) cuts a merge
// short without being the night's failure: no budget_exhausted, and the
// journal entry keeps its reason, attempts and retry time (no penalty).
func TestMergeShutdownIsNotJournaled(t *testing.T) {
	check := func(t *testing.T, f *fakeSite, c Config, seeded NightFailure, parent context.Context, s Summary, err error) {
		t.Helper()
		if !errors.Is(parent.Err(), context.Canceled) {
			t.Fatal("the parent was never canceled")
		}
		starts, puts, _ := f.published()
		if err == nil || starts != 0 || puts != 0 || s.Merged != 0 {
			t.Fatalf("want a failed run with nothing uploaded; got %v starts=%d puts=%d merged=%d", err, starts, puts, s.Merged)
		}
		if len(s.Failures) != 0 {
			t.Fatalf("a shutdown was journaled: %+v", s.Failures)
		}
		got := storedFailure(t, c, f.night)
		if got.Reason != seeded.Reason || got.Attempts != seeded.Attempts || !got.NextRetry.Equal(seeded.NextRetry) {
			t.Fatalf("journal entry changed by a shutdown: got %+v, want %+v", got, seeded)
		}
	}
	t.Run("mid_transfer", func(t *testing.T) {
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		c := pipelineMergeConfig(t, f)
		seeded := seedFailure(t, c, f.night, ErrTransfer, 3)
		parent, cancel := context.WithCancel(context.Background())
		defer cancel()
		var built atomic.Bool
		withBuilder(t, func(r io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
			ns, err := pipeline.Build(r, prep, conf, o)
			built.Store(err == nil)
			return ns, err
		})
		// The fresh originals read after the pack build hangs; the shutdown
		// arrives while it is open.
		f.stallOriginals = func() bool {
			if built.Load() {
				cancel()
				return true
			}
			return false
		}
		s, err := Run(parent, c, io.Discard)
		f.mu.Lock()
		stalled := f.stalled
		f.mu.Unlock()
		if !stalled {
			t.Fatal("the run never reached the fresh originals read")
		}
		check(t, f, c, seeded, parent, s, err)
	})
	t.Run("after_build", func(t *testing.T) {
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		c := pipelineMergeConfig(t, f)
		seeded := seedFailure(t, c, f.night, ErrTransfer, 3)
		parent, cancel := context.WithCancel(context.Background())
		defer cancel()
		withBuilder(t, func(r io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
			ns, err := pipeline.Build(r, prep, conf, o)
			g := r.(guardedFile)
			if err != nil || g.ctx.Err() != nil {
				t.Fatalf("the build must finish its reads before the shutdown: %v %v", err, g.ctx.Err())
			}
			cancel() // the shutdown arrives after the last read
			<-g.ctx.Done()
			return ns, nil
		})
		s, err := Run(parent, c, io.Discard)
		check(t, f, c, seeded, parent, s, err)
	})
}

// The post-build recheck refuses the pack for a shutdown as for the deadline:
// nothing is staged.
func TestPipelinePackRefusesAfterShutdown(t *testing.T) {
	output, work, best := pipelinePackInput(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		ns, err := pipeline.Build(r, prep, c, o)
		if err != nil || r.(guardedFile).ctx.Err() != nil {
			t.Fatalf("the build must finish its reads before the shutdown: %v", err)
		}
		cancel()
		return ns, nil
	})
	_, err := pipelinePack(ctx, Config{}, rules(t), work, output, best)
	_, statErr := os.Stat(filepath.Join(work, "pack"))
	if err != ErrBudget || !errors.Is(ctx.Err(), context.Canceled) || !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("shutdown after the build: err=%v ctx=%v stat=%v, want %v and nothing staged", err, ctx.Err(), statErr, ErrBudget)
	}
}
