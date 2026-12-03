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

func TestRestoreIntentDurableBeforeRename(t *testing.T) {
	game, run, dst := restoreOne(t)
	old := restoreMoveNoReplace
	t.Cleanup(func() { restoreMoveNoReplace = old })
	hit := false
	restoreMoveNoReplace = func(from, to string) error {
		if filepath.ToSlash(from) == filepath.ToSlash(filepath.Join(game, dst)) {
			hit = true
			files, e := filepath.Glob(filepath.Join(game, "RelaxCoachRetired", run, "restore-intent-*.json"))
			if e != nil || len(files) != 1 {
				t.Fatalf("no durable intent before rename: %v %v", files, e)
			}
			b, e := os.ReadFile(files[0])
			var m restoreManifest
			if e != nil || json.Unmarshal(b, &m) != nil || len(m.Entries) != 2 || m.Entries[1].SHA256 == "" {
				t.Fatalf("unverifiable intent %s %v", b, e)
			}
		}
		return old(from, to)
	}
	r := restoreGame(context.Background(), game, restoreClosed)
	if !hit || r.Restored != 1 {
		t.Fatalf("intent boundary %+v", r)
	}
}
func TestRestoreCompletedRunNotOpened(t *testing.T) {
	game, run, _ := restoreOne(t)
	r := restoreGame(context.Background(), game, restoreClosed)
	if r.Restored != 1 {
		t.Fatal(r)
	}
	addonPut(t, game, "RelaxCoachRetired/"+run+"/manifest.json", "invalid after completion")
	if err := os.Symlink(t.TempDir(), filepath.Join(game, "RelaxCoachRetired", run, "later-link")); err != nil {
		t.Fatal(err)
	}
	r = restoreGame(context.Background(), game, restoreClosed)
	if r.Seen || len(r.Blocked) > 0 || r.notice() != "" {
		t.Fatalf("completed run retried: %+v", r)
	}
}
func TestRestoreSaveFileHashMismatch(t *testing.T) {
	game := restoreFixture(t)
	run := "20261201T120000Z"
	src := "WTF/Account/A#1/SavedVariables/RelaxRaidDB.lua"
	dst := "RelaxCoachRetired/" + run + "/" + src
	addonPut(t, game, dst, "old save")
	restoreDocument(t, game, run, "manifest.json", src)
	addonPut(t, game, dst, "changed")
	r := restoreGame(context.Background(), game, restoreClosed)
	if r.Mismatch != 1 {
		t.Fatal(r)
	}
	restoreMissing(t, game, src)
	restoreBytes(t, game, dst, "changed")
}
func TestRestoreAllManifestValidation(t *testing.T) {
	for _, kind := range []string{"root", "parent", "duplicate", "case-collision", "sha", "type", "save-scope", "windows-path"} {
		t.Run(kind, func(t *testing.T) {
			game, run, dst := restoreOne(t)
			entries := restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/ForeverCoach")
			switch kind {
			case "root":
				entries = entries[1:]
			case "parent":
				entries[1]["source"] = "Interface/AddOns/ForeverCoach/sub/Core.lua"
				entries[1]["destination"] = dst + "/sub/Core.lua"
			case "duplicate":
				entries = append(entries, entries[1])
			case "case-collision":
				row := map[string]any{}
				for k, v := range entries[1] {
					row[k] = v
				}
				row["source"] = "Interface/AddOns/ForeverCoach/core.lua"
				row["destination"] = dst + "/core.lua"
				entries = append(entries, row)
			case "sha":
				entries[1]["sha256"] = "invalid"
			case "type":
				entries[1]["type"] = "link"
			case "save-scope":
				entries[1]["source"] = "WTF/Account/A#1/not-saves/X.lua"
				entries[1]["destination"] = "RelaxCoachRetired/" + run + "/WTF/Account/A#1/not-saves/X.lua"
			case "windows-path":
				entries[1]["source"] = "Interface/AddOns/ForeverCoach/C:bad.lua"
				entries[1]["destination"] = dst + "/C:bad.lua"
			}
			restoreWriteDoc(t, game, run, "manifest.json", map[string]any{"schema": 1, "entries": entries})
			before, _ := os.ReadFile(filepath.Join(game, "RelaxCoachRetired", run, "manifest.json"))
			r := restoreGame(context.Background(), game, restoreClosed)
			if len(r.Blocked) == 0 {
				t.Fatalf("invalid manifest accepted %+v", r)
			}
			restoreMissing(t, game, "Interface/AddOns/ForeverCoach")
			restoreBytes(t, game, "RelaxCoachRetired/"+run+"/manifest.json", string(before))
		})
	}
}
func TestRestoreUnsafeIntentAndReceipt(t *testing.T) {
	for _, kind := range []string{"intent-schema", "intent-entries", "receipt-schema", "receipt-entries", "receipt-outcome"} {
		t.Run(kind, func(t *testing.T) {
			game, run, dst := restoreOne(t)
			entries := restoreDocument(t, game, run, "manifest.json", "Interface/AddOns/ForeverCoach")
			sum := restoreKey([]restoreEntry{{Source: "Interface/AddOns/ForeverCoach"}})
			name := "restore-intent-" + sum + ".json"
			doc := map[string]any{"schema": 1, "entries": entries}
			if strings.HasPrefix(kind, "receipt") {
				name = "restore-result-" + sum + ".json"
				doc["outcome"] = "restored"
			}
			switch kind {
			case "intent-schema", "receipt-schema":
				doc["schema"] = 2
			case "intent-entries", "receipt-entries":
				doc["entries"] = []any{}
			case "receipt-outcome":
				doc["outcome"] = "deferred"
			}
			restoreWriteDoc(t, game, run, name, doc)
			r := restoreGame(context.Background(), game, restoreClosed)
			if len(r.Blocked) == 0 {
				t.Fatalf("bad recovery metadata accepted %+v", r)
			}
			restoreMissing(t, game, "Interface/AddOns/ForeverCoach")
			restoreBytes(t, game, dst+"/Core.lua", "original")
		})
	}
}
func TestRestoreRealStartupHealthTransaction(t *testing.T) {
	game, _, dst := restoreOne(t)
	target := filepath.Join(t.TempDir(), "RelaxCoach.exe")
	old, candidate := appTestPE(), appTestPE()
	old[513] = 1
	candidate[513] = 2
	if e := os.WriteFile(target, old, 0700); e != nil {
		t.Fatal(e)
	}
	tx, e := prepareAppTransaction(target, "1.9.0", Version, candidate, []string{"-game", game, "-no-update"}, os.Getpid(), "synthetic-parent")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(target, candidate, 0700); e != nil {
		t.Fatal(e)
	}
	priorRT, priorStartup := appRuntime, appStartup
	t.Cleanup(func() { appRuntime, appStartup = priorRT, priorStartup })
	appRuntime = &appRuntimeState{Target: target, Version: Version, SHA: tx.NewSHA, PID: os.Getpid()}
	if e = initAppStartup(tx.ID); e != nil {
		t.Fatal(e)
	}
	acked := false
	appStartup.send = func(ctx context.Context, got appTransaction) error {
		restoreBytes(t, game, dst+"/Core.lua", "original")
		want := fmt.Sprintf("healthy %s %s %s %d", tx.fingerprint(), Version, tx.NewSHA, os.Getpid())
		if appHealthMessage(got, os.Getpid()) != want {
			t.Fatal("health receipt contract changed")
		}
		acked = true
		return nil
	}
	a := &App{}
	a.setGame(game)
	b := newNativeBridge(a, true, nativeServices{gameOpen: restoreClosed})
	defer b.Close()
	if _, e = b.Call("reportRefresh", nil); e != nil {
		t.Fatal(e)
	}
	if _, e = b.Call("appReady", nil); e != nil {
		t.Fatal(e)
	}
	if !acked || !appStartup.acked {
		t.Fatal("restore before updater acknowledgement")
	}
	restoreBytes(t, game, "Interface/AddOns/ForeverCoach/Core.lua", "original")
}
