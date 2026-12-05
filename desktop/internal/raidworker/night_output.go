package raidworker

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Use the engine's run membership and physical line offsets, not calendar dates
// or only complete bosses. This includes trash, partial fights, encounter tails
// and every intervening byte, including short exits/reentries in the same run.
func nightRange(fights []model.Fight) (offset, length int64) {
	if len(fights) == 0 {
		return 0, 0
	}
	offset = fights[0].Offset
	end := offset
	for _, f := range fights {
		offset = min(offset, f.Offset)
		end = max(end, f.Offset+f.Len)
	}
	return offset, end - offset
}

// Always materialize the selected night, including the unchanged-reference and
// unchanged-baseline paths. Re-encoding and scoring read this same bounded file.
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
	path := filepath.Join(dir, "night.log")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", ErrLocal
	}
	defer out.Close()
	n, err := io.Copy(&budgetWriter{ctx: ctx, w: out, left: a.length}, io.NewSectionReader(f, a.offset, a.length))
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
