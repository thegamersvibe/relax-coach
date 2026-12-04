package raidworker

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A fightSpan contains only the bounded segment index, never retained events.
// Frame bytes outside replaced complete boss fights remain byte-for-byte baseline.
type fightSpan struct {
	Critical                   map[[32]byte]int
	ID                         string
	Safety                     string
	Offset, Length, Start, End int64
	Zone                       int8
	CoverageSum, CoverageCount int64
}

// retainCritical is deliberately strict about decoded non-clock fields.
// A different logger representation may keep the baseline rather than risk loss.
func (a fightSpan) retainCritical(b fightSpan) bool {
	for h, n := range b.Critical {
		if a.Critical[h] < n {
			return false
		}
	}
	return true
}
func (a fightSpan) better(b fightSpan) bool {
	return a.CoverageSum*max(b.CoverageCount, 1) > b.CoverageSum*max(a.CoverageCount, 1)
}

type fightPick struct {
	frame, selected fightSpan
	path            string
}
type fightAssembler struct {
	dir, baseline, nightID string
	picks                  []fightPick
	selectedBytes          int64
}

func newFightAssembler(dir, path string, a Analysis) (*fightAssembler, error) {
	x := &fightAssembler{dir: dir, baseline: path, nightID: a.NightID}
	spans := append([]fightSpan{}, a.spans...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].Offset < spans[j].Offset })
	seen := map[string]bool{}
	var end int64
	for _, s := range spans {
		if s.Length <= 0 || s.Offset < end || s.End <= s.Start || seen[s.ID] {
			return nil, ErrProtocol
		}
		seen[s.ID] = true
		end = s.Offset + s.Length
		x.picks = append(x.picks, fightPick{frame: s, selected: s})
	}
	if len(spans) == 0 {
		return nil, ErrMembership
	}
	return x, nil
}
func (x *fightAssembler) consider(ctx context.Context, path string, a Analysis) error {
	if a.NightID != x.nightID {
		return ErrMembership
	}
	spans := map[string]fightSpan{}
	for _, s := range a.spans {
		if _, ok := spans[s.ID]; ok {
			return ErrProtocol
		}
		spans[s.ID] = s
	}
	f, e := os.Open(path)
	if e != nil {
		return ErrLocal
	}
	defer f.Close()
	for i, p := range x.picks {
		s, ok := spans[p.frame.ID]
		if !ok || !s.better(p.selected) || !s.retainCritical(p.selected) {
			continue
		}
		if s.Offset < 0 || s.Length <= 0 || s.Length > maxDecodedBytes || s.End <= s.Start {
			return ErrParseBudget
		}
		previous := int64(0)
		if p.path != "" {
			previous = p.selected.Length
		}
		if x.selectedBytes-previous+s.Length > maxRawBytes {
			return ErrParseBudget
		}
		name := filepath.Join(x.dir, fmt.Sprintf("selected-%d.log", i))
		out, e := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return ErrLocal
		}
		n, e := io.Copy(&budgetWriter{ctx: ctx, w: out, left: s.Length}, io.NewSectionReader(f, s.Offset, s.Length))
		ce := out.Close()
		if e != nil || ce != nil || n != s.Length {
			return ErrTransfer
		}
		x.selectedBytes += s.Length - previous
		x.picks[i] = fightPick{frame: p.frame, selected: s, path: name}
	}
	return nil
}

type budgetWriter struct {
	ctx  context.Context
	w    io.Writer
	left int64
}

func (w *budgetWriter) Write(b []byte) (int, error) {
	if w.ctx.Err() != nil {
		return 0, ErrBudget
	}
	if int64(len(b)) > w.left {
		return 0, ErrParseBudget
	}
	n, e := w.w.Write(b)
	w.left -= int64(n)
	return n, e
}
func (x *fightAssembler) compose(ctx context.Context) (string, bool, error) {
	changed := false
	for _, p := range x.picks {
		changed = changed || p.path != ""
	}
	if !changed {
		return x.baseline, false, nil
	}
	src, e := os.Open(x.baseline)
	if e != nil {
		return "", false, ErrLocal
	}
	defer src.Close()
	outPath := filepath.Join(x.dir, "composed.log")
	out, e := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if e != nil {
		return "", false, ErrLocal
	}
	defer out.Close()
	w := &budgetWriter{ctx: ctx, w: out, left: maxRawBytes}
	var offset int64
	for _, p := range x.picks {
		if p.path == "" {
			continue
		}
		if _, e = io.CopyN(w, src, p.frame.Offset-offset); e != nil {
			return "", false, ErrTransfer
		}
		if _, e = src.Seek(p.frame.Length, io.SeekCurrent); e != nil {
			return "", false, ErrLocal
		}
		if e = writeAligned(w, p.path, p.selected, p.frame); e != nil {
			return "", false, e
		}
		offset = p.frame.Offset + p.frame.Length
	}
	if _, e = io.Copy(w, src); e != nil {
		return "", false, e
	}
	if e = out.Close(); e != nil {
		return "", false, ErrLocal
	}
	return outPath, true, nil
}
func writeAligned(w io.Writer, path string, from, to fightSpan) error {
	const day = int64(24 * time.Hour / time.Millisecond)
	sourceSpan, targetSpan := from.End-from.Start, to.End-to.Start
	if sourceSpan <= 0 || targetSpan <= 0 || sourceSpan > day || targetSpan > day {
		return ErrProtocol
	}
	f, e := os.Open(path)
	if e != nil {
		return ErrLocal
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		stamp, body, ok := strings.Cut(scan.Text(), "  ")
		dot := strings.LastIndexByte(stamp, '.')
		if !ok || dot < 0 || len(stamp) < dot+5 {
			return ErrProtocol
		}
		tm, e := time.Parse("1/2/2006 15:04:05.000", stamp[:dot+4])
		if e != nil {
			return ErrProtocol
		}
		zone, e := strconv.ParseInt(stamp[dot+4:], 10, 8)
		if e != nil || zone != int64(from.Zone) {
			return ErrProtocol
		}
		delta := tm.UnixMilli() - from.Start
		if delta < -day || delta > day {
			return ErrProtocol
		}
		mapped := to.Start + delta*targetSpan/sourceSpan
		if _, e = fmt.Fprintf(w, "%s%d  %s\r\n", time.UnixMilli(mapped).UTC().Format("1/2/2006 15:04:05.000"), to.Zone, body); e != nil {
			return e
		}
	}
	if scan.Err() != nil {
		return ErrProtocol
	}
	return nil
}
