package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidNoSavedNights fails when Score on this PC left a night file or an
// officer page behind.
func raidNoSavedNights(t *testing.T) {
	t.Helper()
	dir := filepath.Dir(configPath())
	for _, sub := range []string{"raids", "raid-pages"} {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("%s holds %d saved files after a refused score", sub, len(entries))
		}
	}
}

// raidWriteAtKeepTime writes b at offset 0 of path without truncating it and
// puts the modification time back, as an in-place rewrite that hides itself.
func raidWriteAtKeepTime(t *testing.T, path string, b []byte, mod time.Time) {
	t.Helper()
	w, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Error(err)
		return
	}
	if _, err := w.WriteAt(b, 0); err != nil {
		t.Error(err)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Error(err)
	}
}

// The bytes scored must be the removed job's bytes. An equal-length rewrite
// written after the opened log passed its check, and undone (bytes and
// modification time) before the second check, passes both checks; its night
// must still be refused with RemovedLogChanged, with nothing saved or queued.
func TestScoreRemovedLogRefusesSameSizeRewriteWhileScored(t *testing.T) {
	b, m, f, path, raw := removedLogFixture(t)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mod := st.ModTime()
	alternate := bytes.ReplaceAll(raw, []byte("Training Guard"), []byte("Training Scout"))
	if bytes.Equal(alternate, raw) || len(alternate) != len(raw) {
		t.Fatal("the fixture has no equal-length edit to make")
	}
	rewrote, restored := false, false
	raidRemovedChecked = func(p string) {
		raidWriteAtKeepTime(t, p, alternate, mod)
		rewrote = true
	}
	raidRemovedScored = func(p string) {
		raidWriteAtKeepTime(t, p, raw, mod)
		restored = true
	}
	defer func() { raidRemovedChecked, raidRemovedScored = func(string) {}, func(string) {} }()
	_, err = b.Call("scoreRemovedLog", nil)
	if !rewrote {
		t.Fatal("the rewrite hook did not run")
	}
	if err == nil || err.Error() != upload.RemovedLogChanged {
		t.Fatalf("a night scored from rewritten bytes was accepted: err=%v restored=%v pending=%d", err, restored, m.Status().Pending)
	}
	time.Sleep(50 * time.Millisecond)
	if m.Status().Pending != 0 || raidUploadOnlyCalls(f, "/api/raid-logs/upload") != 0 {
		t.Fatal("a night scored from rewritten bytes was queued or sent")
	}
	raidNoSavedNights(t)
	if kept, err := os.ReadFile(path); err != nil || !bytes.Equal(kept, raw) {
		t.Fatal("local combat log not restored", err)
	}
}

// Scoring reads only the checked bytes: a line appended after the opened log
// passed its check (and cut off again before the second check) is not part of
// the scored night, so the night is the removed job's and is saved and queued.
// Reading the whole file instead of the checked section fails this test.
func TestScoreRemovedLogScoresOnlyTheCheckedBytes(t *testing.T) {
	b, m, f, path, raw := removedLogFixture(t)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mod := st.ModTime()
	lines := strings.SplitAfter(strings.TrimRight(string(raw), "\n"), "\n")
	extra := lines[len(lines)-1] + "\n"
	raidRemovedChecked = func(p string) {
		w, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := w.WriteString(extra); err != nil {
			t.Error(err)
		}
		_ = w.Close()
	}
	raidRemovedScored = func(p string) {
		if err := os.Truncate(p, int64(len(raw))); err != nil {
			t.Error(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Error(err)
		}
	}
	defer func() { raidRemovedChecked, raidRemovedScored = func(string) {}, func(string) {} }()
	v, err := b.Call("scoreRemovedLog", nil)
	if err != nil {
		t.Fatalf("the checked bytes were not scored: %v", err)
	}
	if page, _ := v.(string); strings.Contains(page, "data-raid-failed") {
		t.Fatal("Score on this PC failed on the checked bytes")
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	nights, err := filepath.Glob(filepath.Join(filepath.Dir(configPath()), "raids", "*.json"))
	if err != nil || len(nights) == 0 {
		t.Fatalf("no night file saved: %v", err)
	}
	for _, night := range nights {
		data, err := os.ReadFile(night)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ToLower(string(data)), digest) {
			t.Fatalf("saved night %s is not the removed job's bytes (digest %s)", filepath.Base(night), digest)
		}
	}
	raidAutoWait(t, func() bool { return m.Status().Pending > 0 || raidUploadOnlyCalls(f, "/api/raid-logs") > 0 })
}
