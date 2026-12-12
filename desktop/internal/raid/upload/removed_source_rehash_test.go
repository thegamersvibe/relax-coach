package upload

import (
	"os"
	"testing"
)

// A log appended to while Check hashes it is refused: the hash covers the
// first Size bytes only, so Check must look at the file again after hashing.
func TestRemovedLogSourceCheckRefusesAppendWhileHashing(t *testing.T) {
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
	appended := false
	removedLogHashed = func(p string) {
		if p != src.Path {
			t.Errorf("hashed %q, want %q", p, src.Path)
		}
		w, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := w.Write(b); err != nil {
			t.Error(err)
		}
		_ = w.Close()
		appended = true
	}
	defer func() { removedLogHashed = func(string) {} }()
	err = src.Check(f)
	if !appended {
		t.Fatal("the hash hook did not run")
	}
	if err == nil || err.Error() != RemovedLogChanged {
		t.Fatalf("appended while hashed: %v", err)
	}
}
