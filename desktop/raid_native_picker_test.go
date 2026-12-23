package main

import (
	"os"
	"strings"
	"testing"
)

func TestRaidPageNativePickerSpec(t *testing.T) {
	for _, kind := range []string{"log", "officer"} {
		title, flags, filter := nativePickerSpec(kind)
		// Real, existing files and paths only; the working directory stays put.
		if flags&0x1848 != 0x1848 || len(filter) != 4 || filter[3] != "*.*" || !strings.Contains(strings.ToLower(title), kind) {
			t.Fatal("file picker hides files or has wrong purpose")
		}
	}
	title, flags, filter := nativePickerSpec("folder")
	if flags != 0x41 || filter != nil || !strings.Contains(title, "game folder") {
		t.Fatal("folder picker changed")
	}
	source, err := os.ReadFile("native_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"chooseFile: w.chooseFile", "nativePickerSpec(kind)", "raidPickerStart(game)", "w.dispatch(func()"} {
		if !strings.Contains(string(source), want) {
			t.Fatalf("native picker not wired: %s", want)
		}
	}
	main, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	load := strings.Index(string(main), "_, _ = raidConfig()")
	app := strings.Index(string(main), "app := &App{}")
	if load < 0 || load >= app {
		t.Fatal("embedded config not primed at startup")
	}
}
