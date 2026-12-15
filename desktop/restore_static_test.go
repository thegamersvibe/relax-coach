package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRestoreStaticNoDeleteOrReplacingRename(t *testing.T) {
	files, err := filepath.Glob("restore*.go")
	if err != nil {
		t.Fatal(err)
	}
	production := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		production++
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				switch s.Sel.Name {
				case "Remove", "RemoveAll", "Unlink", "Unlinkat", "Rmdir", "Rename", "Renameat", "MoveFile", "MoveFileEx":
					t.Errorf("forbidden delete/replacing-rename capability %s in %s", s.Sel.Name, file)
				}
			}
			return true
		})
	}
	if production < 5 {
		t.Fatal("restore implementation missing")
	}
	for file, want := range map[string]string{"restore_move_linux.go": "const renameNoReplace = 1", "restore_move_windows.go": "restoreMoveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0)", "restore_move_other.go": "atomic no-replace move unavailable"} {
		data, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("unsafe platform primitive %s: %v", file, err)
		}
	}
	main, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(main, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && strings.HasPrefix(id.Name, "restore") {
				t.Errorf("diagnostic/once entrypoint restores: %s", id.Name)
			}
		}
		return true
	})
}
func TestRestoreBoundRootRevalidation(t *testing.T) {
	game, _, dst := restoreOne(t)
	root, err := os.OpenRoot(game)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	old := game + "-old"
	if err = os.Rename(game, old); err != nil {
		if runtime.GOOS == "windows" {
			// The OS itself refuses to rename a folder that has an open root handle,
			// so the swap this test simulates cannot happen there.
			t.Skipf("Windows refuses to swap a folder held by os.OpenRoot: %v", err)
		}
		t.Fatal(err)
	}
	addonPut(t, game, dst+"/Core.lua", "foreign")
	addonPut(t, game, "Interface/AddOns/Foreign/keep.lua", "neighbour")
	if err = restoreRename(root, filepath.FromSlash(dst), filepath.FromSlash("Interface/AddOns/ForeverCoach")); err == nil {
		t.Fatal("changed root accepted")
	}
	restoreBytes(t, game, dst+"/Core.lua", "foreign")
	restoreBytes(t, old, dst+"/Core.lua", "original")
}
func TestRestoreLinkedAncestorAndWholeRunPreflight(t *testing.T) {
	game, run, dst := restoreOne(t)
	entries := restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/ForeverCoach")
	addonPut(t, game, "RelaxCoachRetired/"+run+"/AddOns/RelaxRaid/Core.lua", "raid")
	more := restoreDocument(t, game, run, "unused.json", "Interface/AddOns/RelaxRaid")
	entries = append(entries, more...)
	restoreWriteDoc(t, game, run, "manifest.json", map[string]any{"schema": 1, "entries": entries})
	outside := t.TempDir()
	if e := os.Symlink(outside, filepath.Join(game, "Interface", "AddOns", "RelaxRaid")); e != nil {
		t.Fatal(e)
	}
	r := restoreGame(context.Background(), game, restoreClosed)
	if len(r.Blocked) == 0 {
		t.Fatal("linked later source accepted")
	}
	restoreBytes(t, game, dst+"/Core.lua", "original")
	restoreMissing(t, game, "Interface/AddOns/ForeverCoach")
}
func TestRestoreHardlinkRunUntouched(t *testing.T) {
	game, run, dst := restoreOne(t)
	outside := filepath.Join(t.TempDir(), "outside.lua")
	if e := os.Link(filepath.Join(game, dst, "Core.lua"), outside); e != nil {
		t.Fatal(e)
	}
	r := restoreGame(context.Background(), game, restoreClosed)
	if len(r.Blocked) == 0 {
		t.Fatalf("hardlink moved: %+v", r)
	}
	restoreBytes(t, game, dst+"/Core.lua", "original")
	restoreMissing(t, game, "Interface/AddOns/ForeverCoach")
	restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
}
func TestRestoreStartupAdmission(t *testing.T) {
	game, _, _ := restoreOne(t)
	a := &App{}
	a.setGame(game)
	var b *nativeBridge
	b = newNativeBridge(a, false, nativeServices{gameOpen: restoreClosed, ready: func(context.Context) error {
		if _, e := b.setGame(game); e == nil {
			t.Error("folder switch admitted during startup restore")
		}
		if _, _, e := b.startUpdate(); e == nil {
			b.finishUpdate()
			t.Error("addon operation admitted during startup restore")
		}
		return nil
	}})
	defer b.Close()
	if _, e := b.Call("reportRefresh", nil); e != nil {
		t.Fatal(e)
	}
	if _, e := b.Call("appReady", nil); e != nil {
		t.Fatal(e)
	}
}
