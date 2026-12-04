package raidworker

import (
	"context"
	"runtime/debug"
	"runtime/metrics"
)

const defaultMemoryBytes int64 = 512 << 20

type memoryKey struct{}
type memoryGuard struct {
	limit   uint64
	samples [2]metrics.Sample
	err     error
}

func memoryBytes(n int64) int64 {
	if n == 0 {
		return defaultMemoryBytes
	}
	return n
}

// Go's memory limit alone is soft. Check committed runtime memory as well and
// reserve space before the engine's synchronous detail/scoring projections.
// The process needs additional OS/native headroom; see the operator contract.
func (m *memoryGuard) check(reserve uint64) error {
	if m.err != nil {
		return m.err
	}
	metrics.Read(m.samples[:])
	used := m.samples[0].Value.Uint64() - m.samples[1].Value.Uint64()
	if used+reserve > m.limit {
		debug.FreeOSMemory()
		metrics.Read(m.samples[:])
		used = m.samples[0].Value.Uint64() - m.samples[1].Value.Uint64()
		if used+reserve > m.limit {
			m.err = ErrMemory
		}
	}
	return m.err
}
func guard(ctx context.Context) *memoryGuard { m, _ := ctx.Value(memoryKey{}).(*memoryGuard); return m }
func checkMemory(ctx context.Context) error {
	if m := guard(ctx); m != nil {
		return m.check(0)
	}
	return nil
}
func withMemory(ctx context.Context, n int64) (context.Context, *memoryGuard) {
	if m := guard(ctx); m != nil {
		return ctx, m
	}
	m := &memoryGuard{limit: uint64(memoryBytes(n)) * 7 / 8}
	m.samples[0].Name = "/memory/classes/total:bytes"
	m.samples[1].Name = "/memory/classes/heap/released:bytes"
	return context.WithValue(ctx, memoryKey{}, m), m
}
