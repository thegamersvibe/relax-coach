package raidworker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// pipelinePackInput is the trimmed synthetic night on disk, its analysis and
// an empty attempt work dir: what mergeReference hands pipelinePack.
func pipelinePackInput(t *testing.T) (output, work string, best Analysis) {
	t.Helper()
	night := syntheticNightSegment(t, syntheticLog(t, true, false))
	dir := t.TempDir()
	output, work = filepath.Join(dir, "night.txt"), filepath.Join(dir, "work")
	if err := os.WriteFile(output, night, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(night), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatalf("analyze: %d runs, %v", len(runs), err)
	}
	return output, work, runs[0]
}

// liveRuntimeBytes is what the worker's memory guard measures, after a GC.
func liveRuntimeBytes() uint64 {
	debug.FreeOSMemory()
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64() - s[1].Value.Uint64()
}

// After the build, the run budget and memory ceiling hold for an exhaustion
// that comes after the last read of the trimmed log (fight replay, pack
// encoding): the pack is refused and nothing is staged.
func TestPipelinePackRechecksGuardsAfterBuild(t *testing.T) {
	staged := func(work string) bool {
		_, err := os.Stat(filepath.Join(work, "pack"))
		return !errors.Is(err, os.ErrNotExist)
	}
	t.Run("within_guards", func(t *testing.T) {
		output, work, best := pipelinePackInput(t)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if p, err := pipelinePack(ctx, Config{}, rules(t), work, output, best); err != nil || len(p.Files) < 2 || !staged(work) {
			t.Fatalf("fixture pack not built: %v files=%d", err, len(p.Files))
		}
	})
	t.Run("deadline_after_last_read", func(t *testing.T) {
		output, work, best := pipelinePackInput(t)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
			ns, err := pipeline.Build(r, prep, c, o)
			g := r.(guardedFile)
			if err != nil || g.ctx.Err() != nil {
				t.Fatalf("the build must finish its reads inside the budget: %v %v", err, g.ctx.Err())
			}
			<-g.ctx.Done() // the real run deadline passes after the last read
			return ns, nil
		})
		_, err := pipelinePack(ctx, Config{}, rules(t), work, output, best)
		if err != ErrBudget || ctx.Err() != context.DeadlineExceeded || staged(work) {
			t.Fatalf("late deadline: err=%v ctx=%v staged=%t, want %v and nothing staged", err, ctx.Err(), staged(work), ErrBudget)
		}
	})
	t.Run("memory_after_last_read", func(t *testing.T) {
		output, work, best := pipelinePackInput(t)
		// The guard's ceiling (7/8 of MemoryBytes) is 64 MiB above live memory.
		conf := Config{MemoryBytes: int64((liveRuntimeBytes() + 64<<20) * 8 / 7)}
		var held []byte
		withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
			ns, err := pipeline.Build(r, prep, c, o)
			if err != nil || guard(r.(guardedFile).ctx).check(0) != nil {
				t.Fatalf("the build must finish its reads under the ceiling: %v", err)
			}
			held = make([]byte, 160<<20) // live after the last read
			for i := 0; i < len(held); i += 4096 {
				held[i] = 1
			}
			return ns, nil
		})
		_, err := pipelinePack(context.Background(), conf, rules(t), work, output, best)
		runtime.KeepAlive(held)
		held = nil
		if err != ErrMemory || staged(work) {
			t.Fatalf("late memory pressure: err=%v staged=%t, want %v and nothing staged", err, staged(work), ErrMemory)
		}
	})
}

// The same exhaustions through a whole worker run fail the merge with the
// worker's own reason before upload start: no start, no PUT.
func TestMergeRefusesPackAfterLateExhaustion(t *testing.T) {
	t.Run("deadline", func(t *testing.T) {
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		c := pipelineMergeConfig(t, f)
		c.Budget = 3 * time.Second
		withBuilder(t, func(r io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
			ns, err := pipeline.Build(r, prep, conf, o)
			g := r.(guardedFile)
			if err != nil || g.ctx.Err() != nil {
				t.Fatalf("the build must finish its reads inside the budget: %v %v", err, g.ctx.Err())
			}
			<-g.ctx.Done()
			return ns, nil
		})
		s, err := Run(context.Background(), c, io.Discard)
		requireNothingPublished(t, f, s, err, ErrBudget)
	})
	t.Run("memory", func(t *testing.T) {
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		c := pipelineMergeConfig(t, f)
		c.MemoryBytes = int64((liveRuntimeBytes() + 64<<20) * 8 / 7)
		var held []byte
		withBuilder(t, func(r io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
			ns, err := pipeline.Build(r, prep, conf, o)
			if err != nil || guard(r.(guardedFile).ctx).check(0) != nil {
				t.Fatalf("the build must finish its reads under the ceiling: %v", err)
			}
			held = make([]byte, 160<<20)
			for i := 0; i < len(held); i += 4096 {
				held[i] = 1
			}
			return ns, nil
		})
		s, err := Run(context.Background(), c, io.Discard)
		runtime.KeepAlive(held)
		held = nil
		requireNothingPublished(t, f, s, err, ErrMemory)
	})
}
