package raidworker

import (
	"context"
	"crypto/sha256"
	"io"
	"os"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
)

// Compare one pair on demand, never retain whole-night critical-event maps.
// Multiplicity and every decoded non-clock field must survive replacement.
func retainsCritical(ctx context.Context, oldPath string, old fightSpan, newPath string, incoming fightSpan) (bool, error) {
	ctx, _ = withMemory(ctx, defaultMemoryBytes)
	needed := map[[32]byte]int{}
	read := func(path string, s fightSpan, add bool) error {
		f, e := os.Open(path)
		if e != nil {
			return ErrLocal
		}
		defer f.Close()
		var report logfmt.ParseReport
		for event := range logfmt.Decode(contextReader{ctx, io.NewSectionReader(f, s.Offset, s.Length)}, &report) {
			if ctx.Err() != nil {
				return ErrBudget
			}
			if b := criticalBytes(event); b != nil {
				h := sha256.Sum256(b)
				if add {
					needed[h]++
				} else if needed[h] > 1 {
					needed[h]--
				} else {
					delete(needed, h)
				}
			}
		}
		if e = checkMemory(ctx); e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ErrBudget
		}
		if report.ReadError != nil {
			return ErrTransfer
		}
		return nil
	}
	if e := read(oldPath, old, true); e != nil {
		return false, e
	}
	if e := read(newPath, incoming, false); e != nil {
		return false, e
	}
	return len(needed) == 0, nil
}
