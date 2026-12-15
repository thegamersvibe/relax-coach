package main

import (
	"path/filepath"
	"testing"
	"time"
)

// savedGame reads config.json; a writer holds configMu across its read, temp
// write and replace. Reading outside the lock opens config.json while the
// writer replaces it, and on Windows that open handle can make the replace fail.
func TestSavedGameWaitsForAConfigWriter(t *testing.T) {
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	if err := saveGame(game); err != nil {
		t.Fatal(err)
	}
	configMu.Lock()
	got := make(chan string, 1)
	go func() { got <- savedGame() }()
	select {
	case g := <-got:
		configMu.Unlock()
		t.Fatalf("savedGame read config.json while a writer held configMu (got %q)", g)
	case <-time.After(200 * time.Millisecond):
	}
	configMu.Unlock()
	select {
	case g := <-got:
		if g != game {
			t.Fatalf("savedGame = %q, want %q", g, game)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("savedGame never returned after the writer released configMu")
	}
}
