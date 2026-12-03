package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestoreMissingRetiredCopyNotice(t *testing.T) {
	game, run, dst := restoreOne(t)
	src := "Interface/AddOns/ForeverCoach"
	// The player already put the original back; there is no retained copy.
	if err := os.Rename(filepath.Join(game, dst), filepath.Join(game, src)); err != nil {
		t.Fatal(err)
	}
	r := restoreGame(context.Background(), game, restoreClosed)
	if r.Conflict != 1 || r.Restored != 0 || len(r.Blocked) != 0 {
		t.Fatalf("unexpected outcome: %+v", r)
	}
	restoreBytes(t, game, src+"/Core.lua", "original")
	restoreMissing(t, game, dst)
	if _, err := os.Stat(filepath.Join(game, "RelaxCoachRetired", run, "restored.json")); err != nil {
		t.Fatal(err)
	}
	notice := r.notice()
	if strings.Contains(notice, "retained copies remain") {
		t.Fatalf("notice promises a nonexistent retained copy: %s", notice)
	}
	if !strings.Contains(notice, "1 conflict") || !strings.Contains(notice, "Existing files were not overwritten") {
		t.Fatalf("lost conflict/no-overwrite information: %s", notice)
	}
}
