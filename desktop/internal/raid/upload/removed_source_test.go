package upload

import (
	"io"
	"os"
	"testing"
	"time"
)

// RemovedLogSource.Check binds Score on this PC to the bytes checked at
// removal: an opened handle passes only while the file has the same size,
// modification time and digest, and appending to it after it was opened (as
// the game does to a live log) fails the check again on the same handle.
func TestRemovedLogSourceCheckOnHandle(t *testing.T) {
	b := []byte("synthetic combat line\r\n")
	_, found := foundInput(t, b)
	st, err := os.Stat(found.Path)
	if err != nil {
		t.Fatal(err)
	}
	src := RemovedLogSource{Path: found.Path, Size: st.Size(), ModTime: st.ModTime(), SHA256: found.Found.Source.SHA256}
	f, err := os.Open(found.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := src.Check(f); err != nil {
		t.Fatalf("the removed log itself: %v", err)
	}
	if at, _ := f.Seek(0, io.SeekCurrent); at != 0 {
		t.Fatalf("Check moved the handle to %d", at)
	}
	w, err := os.OpenFile(found.Path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	if err := src.Check(f); err == nil || err.Error() != RemovedLogChanged {
		t.Fatalf("grown after open: %v", err)
	}
	// Same size and time, other bytes: the digest refuses it.
	other := []byte("synthetic combat lime\r\n")
	if err := os.WriteFile(found.Path, other, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(found.Path, time.Now(), src.ModTime); err != nil {
		t.Fatal(err)
	}
	if err := src.Check(f); err == nil || err.Error() != RemovedLogChanged {
		t.Fatalf("same size and time, other bytes: %v", err)
	}
}
