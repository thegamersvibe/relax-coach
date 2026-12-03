package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fixtures use the published schema, not the restore's inventory/encoder.
func restoreFixture(t *testing.T) string {
	t.Helper()
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	addonPut(t, game, "Wow.exe", "synthetic")
	addonPut(t, game, "Interface/AddOns/AHProfit/keep.lua", "profit")
	addonPut(t, game, "Interface/AddOns/Foreign/keep.lua", "neighbour")
	accountSave(t, game, "A#1", "Alpha")
	return game
}
func restoreDocument(t *testing.T, game, run, name string, roots ...string) []map[string]any {
	t.Helper()
	var entries []map[string]any
	for _, source := range roots {
		mirror := strings.TrimPrefix(source, "Interface/")
		destination := "RelaxCoachRetired/" + run + "/" + mirror
		err := filepath.WalkDir(filepath.Join(game, filepath.FromSlash(destination)), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			sub, _ := filepath.Rel(filepath.Join(game, filepath.FromSlash(destination)), p)
			row := map[string]any{"source": filepath.ToSlash(filepath.Join(source, sub)), "destination": filepath.ToSlash(filepath.Join(destination, sub)), "type": "dir"}
			if !d.IsDir() {
				b, e := os.ReadFile(p)
				if e != nil {
					return e
				}
				sum := sha256.Sum256(b)
				row["type"] = "file"
				row["sha256"] = hex.EncodeToString(sum[:])
			}
			entries = append(entries, row)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	restoreWriteDoc(t, game, run, name, map[string]any{"schema": 1, "entries": entries, "opaque": json.RawMessage(`900719925474099312345`)})
	return entries
}
func restoreWriteDoc(t *testing.T, game, run, name string, doc any) {
	t.Helper()
	b, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	addonPut(t, game, "RelaxCoachRetired/"+run+"/"+name, string(b))
}
func restoreStart(t *testing.T, game string, running func(context.Context) (bool, error)) (nativeReport, *nativeBridge) {
	t.Helper()
	a := &App{raidNow: raidTestClock}
	a.setGame(game)
	b := newNativeBridge(a, true, nativeServices{ready: func(context.Context) error { return nil }, gameOpen: running})
	t.Cleanup(b.Close)
	if _, err := b.Call("reportRefresh", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call("appReady", nil); err != nil {
		t.Fatal(err)
	}
	v, err := b.Call("reportRefresh", nil)
	if err != nil {
		t.Fatal(err)
	}
	return v.(nativeReport), b
}
func restoreClosed(context.Context) (bool, error) { return false, nil }
func restoreBytes(t *testing.T, game, path, want string) {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(game, filepath.FromSlash(path)))
	if e != nil || string(b) != want {
		t.Fatalf("%s: bytes=%q err=%v want=%q", path, b, e, want)
	}
}
func restoreMissing(t *testing.T, game, path string) {
	t.Helper()
	if _, e := os.Lstat(filepath.Join(game, filepath.FromSlash(path))); !os.IsNotExist(e) {
		t.Fatalf("expected absent %s: %v", path, e)
	}
}
func restoreNotice(t *testing.T, v nativeReport, want string) {
	t.Helper()
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if !strings.Contains(fmt.Sprint(m["RestoreNotice"]), want) {
		t.Fatalf("restore notice %v does not contain %q", m["RestoreNotice"], want)
	}
}
func TestRestoreConflictsAndMismatches(t *testing.T) {
	for _, kind := range []string{"source-exists", "file-hash", "dir-added", "dir-missing"} {
		t.Run(kind, func(t *testing.T) {
			game := restoreFixture(t)
			run := "20261201T120000Z"
			src := "Interface/AddOns/ForeverCoach"
			dst := "RelaxCoachRetired/" + run + "/AddOns/ForeverCoach"
			addonPut(t, game, dst+"/Core.lua", "original")
			restoreDocument(t, game, run, "manifest.json", src)
			switch kind {
			case "source-exists":
				addonPut(t, game, src+"/Core.lua", "new installed")
			case "file-hash":
				addonPut(t, game, dst+"/Core.lua", "changed")
			case "dir-added":
				addonPut(t, game, dst+"/extra.lua", "extra")
			case "dir-missing":
				if e := os.Remove(filepath.Join(game, dst, "Core.lua")); e != nil {
					t.Fatal(e)
				}
			}
			v, _ := restoreStart(t, game, restoreClosed)
			if kind == "source-exists" {
				restoreBytes(t, game, src+"/Core.lua", "new installed")
				restoreNotice(t, v, "1 conflict")
			} else {
				restoreMissing(t, game, src)
				restoreNotice(t, v, "1 mismatch")
			}
			if _, e := os.Stat(filepath.Join(game, dst)); e != nil {
				t.Fatal(e)
			}
			if _, e := os.Stat(filepath.Join(game, "RelaxCoachRetired", run, "restored.json")); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestRestoreSavedVariablesDeferred(t *testing.T) {
	for _, state := range []string{"running", "unknown"} {
		t.Run(state, func(t *testing.T) {
			game := restoreFixture(t)
			run := "20261201T120000Z"
			sv := "WTF/Account/A#1/SavedVariables/RelaxRaidDB.lua"
			dst := "RelaxCoachRetired/" + run + "/" + sv
			addonPut(t, game, dst, "stray save")
			addonPut(t, game, "RelaxCoachRetired/"+run+"/AddOns/RelaxRaid/Core.lua", "addon")
			restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/RelaxRaid", sv)
			v, _ := restoreStart(t, game, func(context.Context) (bool, error) {
				if state == "unknown" {
					return false, fmt.Errorf("unknown")
				}
				return true, nil
			})
			restoreBytes(t, game, "Interface/AddOns/RelaxRaid/Core.lua", "addon")
			restoreBytes(t, game, dst, "stray save")
			restoreMissing(t, game, sv)
			restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
			restoreNotice(t, v, "1 deferred")
			restoreNotice(t, v, "Close WoW")
			v, _ = restoreStart(t, game, restoreClosed)
			restoreBytes(t, game, sv, "stray save")
			restoreMissing(t, game, dst)
			restoreNotice(t, v, "1 restored")
		})
	}
}
func TestRestorePendingResolution(t *testing.T) {
	for _, state := range []string{"destination", "source", "both", "neither", "changed-source", "changed-destination"} {
		t.Run(state, func(t *testing.T) {
			game := restoreFixture(t)
			run := "20261201T120000Z"
			src := "Interface/AddOns/ForeverCoach"
			dst := "RelaxCoachRetired/" + run + "/AddOns/ForeverCoach"
			addonPut(t, game, dst+"/Core.lua", "original")
			restoreDocument(t, game, run, "pending.json", src)
			switch state {
			case "source", "changed-source":
				if e := os.Rename(filepath.Join(game, dst), filepath.Join(game, src)); e != nil {
					t.Fatal(e)
				}
				if state == "changed-source" {
					addonPut(t, game, src+"/Core.lua", "changed")
				}
			case "both":
				addonPut(t, game, src+"/Core.lua", "original")
			case "neither":
				if e := os.RemoveAll(filepath.Join(game, dst)); e != nil {
					t.Fatal(e)
				}
			case "changed-destination":
				addonPut(t, game, dst+"/Core.lua", "changed")
			}
			before, _ := os.ReadFile(filepath.Join(game, "RelaxCoachRetired", run, "pending.json"))
			v, _ := restoreStart(t, game, restoreClosed)
			if state == "destination" || state == "source" {
				restoreBytes(t, game, src+"/Core.lua", "original")
				restoreMissing(t, game, "RelaxCoachRetired/"+run+"/pending.json")
				if _, e := os.Stat(filepath.Join(game, "RelaxCoachRetired", run, "restored.json")); e != nil {
					t.Fatal(e)
				}
			} else {
				restoreNotice(t, v, "manual inspection")
				if strings.Contains(fmt.Sprint(v), "will retry") {
					t.Fatal("blocked recovery promised retry")
				}
				restoreBytes(t, game, "RelaxCoachRetired/"+run+"/pending.json", string(before))
				restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
			}
		})
	}
}
func TestRestoreMultipleRuns(t *testing.T) {
	game := restoreFixture(t)
	for i, run := range []string{"20261201T120000Z", "20261201T120000Z-1", "20261202T120000Z"} {
		name := []string{"ForeverCoach", "RelaxRaid", "Journey"}[i]
		addonPut(t, game, "RelaxCoachRetired/"+run+"/AddOns/"+name+"/Core.lua", name)
		restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/"+name)
	}
	v, _ := restoreStart(t, game, restoreClosed)
	restoreNotice(t, v, "3 restored")
	for _, name := range []string{"ForeverCoach", "RelaxRaid", "Journey"} {
		restoreBytes(t, game, "Interface/AddOns/"+name+"/Core.lua", name)
	}
}
func TestRestoreUnsafeRunNoChanges(t *testing.T) {
	for _, kind := range []string{"schema", "unparseable", "escape-source", "escape-destination", "foreign-root", "linked-file", "linked-parent", "invalid-game"} {
		t.Run(kind, func(t *testing.T) {
			game := restoreFixture(t)
			run := "20261201T120000Z"
			dst := "RelaxCoachRetired/" + run + "/AddOns/ForeverCoach"
			addonPut(t, game, dst+"/Core.lua", "original")
			entries := restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/ForeverCoach")
			switch kind {
			case "schema":
				restoreWriteDoc(t, game, run, "manifest.json", map[string]any{"schema": 2, "entries": entries})
			case "unparseable":
				addonPut(t, game, "RelaxCoachRetired/"+run+"/manifest.json", "{")
			case "escape-source":
				entries[0]["source"] = "../outside"
				restoreWriteDoc(t, game, run, "manifest.json", map[string]any{"schema": 1, "entries": entries})
			case "escape-destination":
				entries[0]["destination"] = "RelaxCoachRetired/other/AddOns/ForeverCoach"
				restoreWriteDoc(t, game, run, "manifest.json", map[string]any{"schema": 1, "entries": entries})
			case "foreign-root":
				entries[0]["source"] = "Interface/AddOns/AHProfit"
				restoreWriteDoc(t, game, run, "manifest.json", map[string]any{"schema": 1, "entries": entries})
			case "linked-file":
				p := filepath.Join(game, dst, "Core.lua")
				if e := os.Remove(p); e != nil {
					t.Fatal(e)
				}
				outside := filepath.Join(t.TempDir(), "outside.lua")
				if e := os.WriteFile(outside, []byte("original"), 0600); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(outside, p); e != nil {
					t.Fatal(e)
				}
			case "linked-parent":
				p := filepath.Join(game, "Interface", "AddOns")
				other := filepath.Join(t.TempDir(), "AddOns")
				if e := os.Rename(p, other); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(other, p); e != nil {
					t.Fatal(e)
				}
			case "invalid-game":
				p := filepath.Join(filepath.Dir(game), "ordinary")
				if e := os.Rename(game, p); e != nil {
					t.Fatal(e)
				}
				game = p
			}
			before, _ := os.ReadFile(filepath.Join(game, "RelaxCoachRetired", run, "manifest.json"))
			v, _ := restoreStart(t, game, restoreClosed)
			restoreMissing(t, game, "Interface/AddOns/ForeverCoach")
			restoreBytes(t, game, "RelaxCoachRetired/"+run+"/manifest.json", string(before))
			restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
			restoreNotice(t, v, "manual inspection")
		})
	}
}
func TestRestoreHappyPathOfficerAndNeighbours(t *testing.T) {
	game := restoreFixture(t)
	run := "20261201T120000Z"
	raidRankSave(t, game, "A#1", officerSave())
	var roots []string
	for _, name := range []string{"ForeverCoach", "RelaxRaid", "Journey", "RelaxQuestPlanner"} {
		roots = append(roots, "Interface/AddOns/"+name)
		addonPut(t, game, "RelaxCoachRetired/"+run+"/AddOns/"+name+"/Core.lua", name)
	}
	restoreDocument(t, game, run, "manifest.json", roots...)
	v, b := restoreStart(t, game, restoreClosed)
	for _, name := range []string{"ForeverCoach", "RelaxRaid", "Journey", "RelaxQuestPlanner"} {
		restoreBytes(t, game, "Interface/AddOns/"+name+"/Core.lua", name)
		restoreMissing(t, game, "RelaxCoachRetired/"+run+"/AddOns/"+name)
	}
	restoreNotice(t, v, "4 restored")
	if !v.HasRaids {
		t.Fatal("untouched real officer save no longer opens Raids")
	}
	if _, err := b.Call("raidPage", nil); err != nil {
		t.Fatal(err)
	}
	restoreBytes(t, game, "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", officerSave())
	restoreBytes(t, game, "Interface/AddOns/AHProfit/keep.lua", "profit")
	restoreBytes(t, game, "Interface/AddOns/Foreign/keep.lua", "neighbour")
	if _, err := os.Stat(filepath.Join(game, "RelaxCoachRetired", run, "restored.json")); err != nil {
		t.Fatal(err)
	}
	// A terminal run is never retried, even if another occupant appears there.
	addonPut(t, game, "RelaxCoachRetired/"+run+"/AddOns/ForeverCoach/Core.lua", "later occupant")
	v, _ = restoreStart(t, game, restoreClosed)
	restoreBytes(t, game, "RelaxCoachRetired/"+run+"/AddOns/ForeverCoach/Core.lua", "later occupant")
	restoreNotice(t, v, "")
}
