package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The whole path in the app: a log scored before its last line was written is
// scored again by the upload worker and arrives complete, with nothing done by
// the user. The bridge itself supplies the scorer.
func TestRaidGrownLogUploadsByItself(t *testing.T) {
	game, a, first := raidOpeningFixture(t)
	path, full := raidAutoLog(t, game)
	m, f, stateDir := raidAutoUploads(t, first, true, true)
	b := newNativeBridge(a, true, nativeServices{uploads: m})
	t.Cleanup(b.Close)
	short := full[:bytes.LastIndexByte(full[:len(full)-1], '\n')+1]
	if err := os.WriteFile(path, short, 0600); err != nil {
		t.Fatal(err)
	}
	raidCallHTML(t, b, "raidOpen", path)
	if _, in := raidAutoQueued(t, stateDir); !strings.Contains(string(in.Nights[0].Bytes), raidUploadHash(short)) {
		t.Fatal("the queued score is not of the short log")
	}
	if err := os.WriteFile(path, full, 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	m.Start()
	raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Pending == 0 })
	m.Close()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.nights) != 1 || !bytes.Contains(f.nights[0], []byte(raidUploadHash(full))) {
		t.Fatalf("%d nights sent, or not the new score", len(f.nights))
	}
	if len(f.raw) != 1 || !bytes.Equal(f.raw[raidUploadHash(full)], full) || !f.complete[raidUploadHash(full)] {
		t.Fatalf("the complete log did not arrive: %v", f.calls)
	}
}

// An upload-only job stays upload-only, and closing the app stops the read.
func TestRaidGrownLogRescorer(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, full := raidAutoLog(t, game)
	raidAutoUploads(t, b, true, true)
	old, _, err := b.uploadOnlyInput(path)
	if err != nil || old.Found == nil {
		t.Fatal("no upload-only input", err)
	}
	full = append(full, '\n')
	if err := os.WriteFile(path, full, 0600); err != nil {
		t.Fatal(err)
	}
	in, _, err := b.rescoreGrownLog(context.Background(), old)
	if err != nil || in.Found == nil || in.Found.Source.SHA256 != raidUploadHash(full) || len(in.Nights) != 0 || in.Path != path {
		t.Fatalf("%+v %v", in, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), -time.Second)
	defer cancel()
	for _, old := range []upload.RawInput{{Path: path}, old} {
		if _, _, err := b.rescoreGrownLog(ctx, old); err == nil {
			t.Fatal("scored after the app closed")
		}
	}
}
