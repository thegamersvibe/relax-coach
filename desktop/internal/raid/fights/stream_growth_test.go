package fights

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// growSeeker is a log WoW is still writing: it appends extra between the passes.
type growSeeker struct {
	data  []byte
	pos   int64
	extra []byte
	done  bool
}

func (g *growSeeker) Read(b []byte) (int, error) {
	if g.pos >= int64(len(g.data)) {
		return 0, io.EOF
	}
	n := copy(b, g.data[g.pos:])
	g.pos += int64(n)
	return n, nil
}

func (g *growSeeker) Seek(o int64, w int) (int64, error) {
	if w == io.SeekStart && !g.done { // rewind between the passes: WoW appends now
		g.done = true
		g.data = append(g.data, g.extra...)
	}
	switch w {
	case io.SeekStart:
		g.pos = o
	case io.SeekCurrent:
		g.pos += o
	case io.SeekEnd:
		g.pos = int64(len(g.data)) + o
	}
	return g.pos, nil
}

func drainDecoder(r io.Reader, emit func(model.Event)) error {
	if _, err := io.Copy(io.Discard, r); err != nil {
		return err
	}
	for _, e := range boss(7, 0) {
		emit(e)
	}
	return nil
}

func TestStreamIgnoresBytesAppendedDuringRead(t *testing.T) {
	g := &growSeeker{data: []byte("line one\nline two\n"), extra: []byte("appended later\n")}
	res, err := Stream(g, drainDecoder, params(), func(StreamedFight) error { return nil })
	if err != nil {
		t.Fatalf("a growing log must still be read: %v", err)
	}
	if res.Source.Bytes != 18 {
		t.Fatalf("source bytes = %d, want the 18 read by the index pass", res.Source.Bytes)
	}
}

type rewriteSeeker struct {
	*bytes.Reader
	seeks   int
	changed []byte
}

func (r *rewriteSeeker) Seek(o int64, w int) (int64, error) {
	r.seeks++
	if r.seeks == 2 { // rewind before the second pass: already-read bytes now differ
		r.Reader = bytes.NewReader(r.changed)
	}
	return r.Reader.Seek(o, w)
}

func TestStreamStillRefusesRewrittenBytes(t *testing.T) {
	r := &rewriteSeeker{Reader: bytes.NewReader([]byte("line one\nline two\n")), changed: []byte("LINE ONE\nline two\n")}
	_, err := Stream(r, drainDecoder, params(), func(StreamedFight) error { return nil })
	if !errors.Is(err, errChangedBetweenPasses) {
		t.Fatalf("rewritten log must be refused, got %v", err)
	}
}
