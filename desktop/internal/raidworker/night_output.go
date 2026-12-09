package raidworker

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Use the engine's run membership and physical line offsets, not calendar dates
// or only complete bosses. This includes trash, partial fights, encounter tails
// and every intervening byte, including short exits/reentries in the same run.
// The range ends at the run's last consumed line (fights.Run.LastOffset): the
// line before whatever ended the run, or its zone exit. Those lines tell the
// engine how the last pull ended (the exit, idle lines past the pull gap, a
// cancelled exit); without them the trimmed file stops right after that pull,
// which reads as a log cut mid-pull. The event that ended the run is not kept.
func nightRange(run fights.Run) (offset, length int64) {
	if len(run.Fights) == 0 {
		return 0, 0
	}
	offset = run.Fights[0].Offset
	end := offset
	for _, f := range run.Fights {
		offset = min(offset, f.Offset)
		end = max(end, f.Offset+f.Len)
	}
	end = max(end, run.LastOffset+run.LastLen)
	return offset, end - offset
}

// Always materialize the selected night, including the unchanged-reference and
// unchanged-baseline paths. The analysis range starts after the previous run's
// end (its last consumed line, or byte zero), so every gap byte belongs to the
// later run.
// Prepend the governing header when it lies before that range; use the engine's
// decoder to recognize it, and copy the original line bytes without rewriting.
// Re-encoding and scoring read this same bounded file.
func trimNight(ctx context.Context, dir, source string, a Analysis) (string, error) {
	if a.offset < 0 || a.length <= 0 || a.length > maxRawBytes || a.offset > maxRawBytes-a.length {
		return "", ErrParseBudget
	}
	f, err := os.Open(source)
	if err != nil {
		return "", ErrLocal
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || a.offset+a.length > st.Size() {
		return "", ErrIntegrity
	}
	var headerOffset, headerLength int64
	if a.offset > 0 {
		var report logfmt.ParseReport
		for event := range logfmt.Decode(contextReader{ctx, io.NewSectionReader(f, 0, a.offset)}, &report) {
			if event.Kind == model.Header {
				headerOffset, headerLength = event.Offset, event.Len
			}
		}
		if ctx.Err() != nil {
			return "", ErrBudget
		}
		if report.ReadError != nil {
			return "", ErrTransfer
		}
	}
	if headerLength > maxRawBytes-a.length {
		return "", ErrParseBudget
	}
	path := filepath.Join(dir, "night.log")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", ErrLocal
	}
	defer out.Close()
	w := &budgetWriter{ctx: ctx, w: out, left: maxRawBytes}
	if headerLength > 0 {
		n, err := io.Copy(w, io.NewSectionReader(f, headerOffset, headerLength))
		if err != nil {
			return "", err
		}
		if n != headerLength {
			return "", ErrTransfer
		}
	}
	n, err := io.Copy(w, io.NewSectionReader(f, a.offset, a.length))
	if err != nil {
		return "", err
	}
	if n != a.length {
		return "", ErrTransfer
	}
	if err := out.Close(); err != nil {
		return "", ErrLocal
	}
	return path, nil
}
