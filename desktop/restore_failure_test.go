package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restoreOne(t *testing.T) (string, string, string) {
	t.Helper()
	game := restoreFixture(t)
	run := "20261201T120000Z"
	dst := "RelaxCoachRetired/" + run + "/AddOns/ForeverCoach"
	addonPut(t, game, dst+"/Core.lua", "original")
	restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/ForeverCoach")
	return game, run, dst
}
func restoreCrash(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if v := recover(); v != "simulated crash" {
			t.Fatalf("wanted crash, got %v", v)
		}
	}()
	fn()
	t.Fatal("crash seam not reached")
}
func TestRestoreCrashBeforeAfterRename(t *testing.T) {
	for _, point := range []string{"before", "after", "result", "clear"} {
		t.Run(point, func(t *testing.T) {
			game, run, dst := restoreOne(t)
			old := restoreRename
			t.Cleanup(func() { restoreRename = old })
			restoreRename = func(root *os.Root, from, to string) error {
				user := filepath.ToSlash(from) == dst
				crash := user && (point == "before" || point == "after") || point == "result" && strings.Contains(to, "restore-result-") || point == "clear" && strings.Contains(to, "-settled.json")
				if crash && point != "after" {
					panic("simulated crash")
				}
				err := old(root, from, to)
				if err == nil && crash {
					panic("simulated crash")
				}
				return err
			}
			restoreCrash(t, func() { restoreGame(context.Background(), game, restoreClosed) })
			restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
			restoreRename = old
			r := restoreGame(context.Background(), game, restoreClosed)
			if len(r.Blocked) > 0 || r.Conflict != 0 {
				t.Fatalf("recovery %+v", r)
			}
			restoreBytes(t, game, "Interface/AddOns/ForeverCoach/Core.lua", "original")
			restoreMissing(t, game, dst)
			if _, e := os.Stat(filepath.Join(game, "RelaxCoachRetired", run, "restored.json")); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestRestoreLateSourceNoReplace(t *testing.T) {
	for _, kind := range []string{"file", "directory"} {
		t.Run(kind, func(t *testing.T) {
			game, run, dst := restoreOne(t)
			src := "Interface/AddOns/ForeverCoach"
			if kind == "file" {
				game = restoreFixture(t)
				src = "WTF/Account/A#1/SavedVariables/RelaxRaidDB.lua"
				dst = "RelaxCoachRetired/" + run + "/" + src
				addonPut(t, game, dst, "original")
				restoreDocument(t, game, run, "manifest.json", src)
			}
			old := restoreMoveNoReplace
			t.Cleanup(func() { restoreMoveNoReplace = old })
			hit := false
			restoreMoveNoReplace = func(from, to string) error {
				if filepath.ToSlash(from) == filepath.ToSlash(filepath.Join(game, dst)) {
					hit = true
					if kind == "file" {
						addonPut(t, game, src, "late")
					} else {
						addonPut(t, game, src+"/Core.lua", "late")
					}
				}
				return old(from, to)
			}
			r := restoreGame(context.Background(), game, restoreClosed)
			if !hit || r.Conflict != 1 || r.Restored != 0 {
				t.Fatalf("late source %+v hit=%v", r, hit)
			}
			if kind == "file" {
				restoreBytes(t, game, src, "late")
				restoreBytes(t, game, dst, "original")
			} else {
				restoreBytes(t, game, src+"/Core.lua", "late")
				restoreBytes(t, game, dst+"/Core.lua", "original")
			}
		})
	}
}
func TestRestorePostMoveVerification(t *testing.T) {
	game, run, dst := restoreOne(t)
	old := restoreRename
	t.Cleanup(func() { restoreRename = old })
	restoreRename = func(root *os.Root, from, to string) error {
		e := old(root, from, to)
		if e == nil && filepath.ToSlash(from) == dst {
			addonPut(t, game, "Interface/AddOns/ForeverCoach/extra.lua", "added after rename")
		}
		return e
	}
	r := restoreGame(context.Background(), game, restoreClosed)
	if len(r.Blocked) == 0 || r.Restored != 0 {
		t.Fatalf("unverified success %+v", r)
	}
	restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
	restoreRename = old
	r = restoreGame(context.Background(), game, restoreClosed)
	if len(r.Blocked) == 0 {
		t.Fatal("unverifiable interrupted move accepted")
	}
}
func TestRestoreProcessRecheckAndExactSaveNames(t *testing.T) {
	for _, name := range []string{"RelaxRaidCharDB.lua", "RelaxRaidDB.lua.bak", "Journey_Account.lua", "Journey_Character.lua.bak"} {
		t.Run(name, func(t *testing.T) {
			game := restoreFixture(t)
			run := "20261201T120000Z"
			src := "WTF/Account/A#1/Realm/Alpha/SavedVariables/" + name
			dst := "RelaxCoachRetired/" + run + "/" + src
			addonPut(t, game, dst, "exact bytes")
			restoreDocument(t, game, run, "manifest.json", src)
			calls := 0
			r := restoreGame(context.Background(), game, func(context.Context) (bool, error) { calls++; return calls > 1, nil })
			if r.Deferred != 1 || calls != 2 {
				t.Fatalf("process recheck %+v calls=%d", r, calls)
			}
			restoreMissing(t, game, src)
			restoreBytes(t, game, dst, "exact bytes")
			r = restoreGame(context.Background(), game, restoreClosed)
			if r.Restored != 1 {
				t.Fatalf("resume %+v", r)
			}
			restoreBytes(t, game, src, "exact bytes")
		})
	}
}
func TestRestorePendingOpaqueAndCrashPublication(t *testing.T) {
	for _, point := range []string{"none", "archive", "publish", "settle", "conflicting-extension"} {
		t.Run(point, func(t *testing.T) {
			game, run, _ := restoreOne(t)
			pending := "RelaxCoachRetired/" + run + "/AddOns/RelaxRaid"
			addonPut(t, game, pending+"/Core.lua", "raid")
			entries := restoreDocument(t, game, run, "pending.json", "Interface/AddOns/RelaxRaid")
			entries[0]["extension"] = json.RawMessage(`{"large":900719925474099355555}`)
			opaque := json.RawMessage(`900719925474099312345`)
			if point == "conflicting-extension" {
				opaque = json.RawMessage(`1`)
			}
			restoreWriteDoc(t, game, run, "pending.json", map[string]any{"schema": 1, "entries": entries, "opaque": opaque, "new": true})
			original, _ := os.ReadFile(filepath.Join(game, "RelaxCoachRetired", run, "manifest.json"))
			intent, _ := os.ReadFile(filepath.Join(game, "RelaxCoachRetired", run, "pending.json"))
			if point == "conflicting-extension" {
				r := restoreGame(context.Background(), game, restoreClosed)
				if len(r.Blocked) == 0 {
					t.Fatal("conflicting opaque extension lost")
				}
				restoreBytes(t, game, "RelaxCoachRetired/"+run+"/manifest.json", string(original))
				restoreBytes(t, game, "RelaxCoachRetired/"+run+"/pending.json", string(intent))
				return
			}
			old := restoreRename
			t.Cleanup(func() { restoreRename = old })
			if point != "none" {
				restoreRename = func(root *os.Root, from, to string) error {
					err := old(root, from, to)
					target := filepath.Base(to)
					if err == nil && (point == "archive" && target == "restore-manifest-original.json" || point == "publish" && target == "manifest.json" || point == "settle" && target == "restore-pending-resolved.json") {
						panic("simulated crash")
					}
					return err
				}
				restoreCrash(t, func() { restoreGame(context.Background(), game, restoreClosed) })
				restoreRename = old
			}
			r := restoreGame(context.Background(), game, restoreClosed)
			if len(r.Blocked) > 0 {
				t.Fatalf("resolution %+v", r)
			}
			restoreBytes(t, game, "RelaxCoachRetired/"+run+"/restore-manifest-original.json", string(original))
			restoreBytes(t, game, "RelaxCoachRetired/"+run+"/restore-pending-resolved.json", string(intent))
			b, e := os.ReadFile(filepath.Join(game, "RelaxCoachRetired", run, "manifest.json"))
			if e != nil || !strings.Contains(string(b), "900719925474099355555") || !strings.Contains(string(b), "900719925474099312345") {
				t.Fatalf("opaque values changed %s %v", b, e)
			}
			restoreBytes(t, game, "Interface/AddOns/RelaxRaid/Core.lua", "raid")
			restoreBytes(t, game, "Interface/AddOns/ForeverCoach/Core.lua", "original")
		})
	}
}
func TestRestoreHealthBeforeMoveAndOnce(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			game, _, dst := restoreOne(t)
			a := &App{}
			a.setGame(game)
			acked := false
			b := newNativeBridge(a, true, nativeServices{gameOpen: restoreClosed, ready: func(context.Context) error {
				restoreBytes(t, game, dst+"/Core.lua", "original")
				if fail {
					return fmt.Errorf("no ack")
				}
				acked = true
				return nil
			}})
			defer b.Close()
			if _, e := b.Call("appReady", nil); e == nil {
				t.Fatal("restore before rendered report")
			}
			if _, e := b.Call("reportRefresh", nil); e != nil {
				t.Fatal(e)
			}
			_, e := b.Call("appReady", nil)
			if fail {
				if e == nil {
					t.Fatal("ack failure ignored")
				}
				restoreBytes(t, game, dst+"/Core.lua", "original")
				return
			}
			if e != nil || !acked {
				t.Fatalf("ack %v %v", acked, e)
			}
			restoreBytes(t, game, "Interface/AddOns/ForeverCoach/Core.lua", "original")
			v, e := b.Call("appReady", nil)
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(fmt.Sprint(v), "1 restored") {
				t.Fatalf("startup did not return the restore notice: %v", v)
			}
		})
	}
}
