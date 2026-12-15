//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// holdConfig opens config.json the way os.ReadFile, an antivirus scan or an
// indexer may: shared for read and write, NOT for delete. While this handle is
// open, Windows refuses to replace the file.
func holdConfig(t *testing.T) windows.Handle {
	t.Helper()
	name, err := windows.UTF16PtrFromString(configPath())
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Precondition: the hold really blocks a replace, or this test proves nothing.
	probe := configPath() + ".probe"
	if err := os.WriteFile(probe, []byte("{}"), 0600); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	defer os.Remove(probe)
	if err := os.Rename(probe, configPath()); err == nil {
		windows.CloseHandle(h)
		t.Fatal("precondition: config.json was replaced while a handle without FILE_SHARE_DELETE was open")
	}
	return h
}

func TestConfigSaveRetriesWhileAReaderBrieflyHoldsTheFile(t *testing.T) {
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	other := filepath.Join(t.TempDir(), "_forever_")
	if err := saveGame(game); err != nil {
		t.Fatal(err)
	}
	h := holdConfig(t)
	released := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		windows.CloseHandle(h)
		close(released)
	}()
	err := saveGame(other)
	<-released
	if err != nil {
		t.Fatalf("save while a reader held config.json for 100 ms: %v", err)
	}
	if g := savedGame(); g != other {
		t.Fatalf("saved game = %q, want %q", g, other)
	}
}

func TestConfigSaveGivesUpOnAPermanentHoldAndKeepsTheOldFile(t *testing.T) {
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	other := filepath.Join(t.TempDir(), "_forever_")
	if err := saveGame(game); err != nil {
		t.Fatal(err)
	}
	h := holdConfig(t)
	start := time.Now()
	err := saveGame(other)
	elapsed := time.Since(start)
	windows.CloseHandle(h)
	if err == nil {
		t.Fatal("replace reported success while config.json could not be replaced")
	}
	if elapsed > 5*time.Second {
		t.Fatalf("save retried for %s; the retry must stay bounded", elapsed)
	}
	if g := savedGame(); g != game {
		t.Fatalf("saved game = %q after a refused replace, want the old %q", g, game)
	}
}
