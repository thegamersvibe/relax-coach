package main

// Compiled ONLY inside git archive of the exact published 1.9.0 commit.
import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPublished190UpdatesToActual196AppOnly(t *testing.T) {
	if Version != "1.9.0" {
		t.Fatalf("not the published app: %s", Version)
	}
	dir := os.Getenv("RC_ASSETS")
	exe, e := os.ReadFile(filepath.Join(dir, "RelaxCoach.exe"))
	if e != nil {
		t.Fatal(e)
	}
	sums, e := os.ReadFile(filepath.Join(dir, "SHA256SUMS.txt"))
	if e != nil {
		t.Fatal(e)
	}
	requests := map[string]int{}
	release := appTestRelease("v1.9.16")
	assets := release["assets"].([]map[string]any)
	assets = append(assets, map[string]any{"name": "RelaxCoach-RaidBundle-1.9.16.zip", "browser_download_url": addonReleasePrefix + "download/v1.9.16/RelaxCoach-RaidBundle-1.9.16.zip"})
	release["assets"] = assets
	u := appTestUpdater(t, func(w http.ResponseWriter, r *http.Request) {
		requests[r.URL.Path]++
		switch {
		case strings.HasSuffix(r.URL.Path, "/latest"):
			json.NewEncoder(w).Encode(release)
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS.txt"):
			w.Write(sums)
		case strings.HasSuffix(r.URL.Path, "/RelaxCoach.exe"):
			w.Write(exe)
		default:
			t.Errorf("published updater fetched a bundle/unexpected path: %s", r.URL.Path)
			http.Error(w, "not an app asset", 404)
		}
	})
	root := t.TempDir()
	target := filepath.Join(root, "RelaxCoach.exe")
	old := appTestPE()
	old[513] = 1
	if e = os.WriteFile(target, old, 0700); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"Interface/AddOns/RelaxRaid/Core.lua", "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", "neighbour.txt"} {
		addonPut(t, root, p, "untouched")
	}
	rt := appRuntimeState{Target: target, SHA: appDigest(old), Version: Version, PID: os.Getpid(), Started: "synthetic-parent", Args: []string{"-game", root, "-no-update"}}
	handoffs, moves := 0, 0
	b := newNativeBridge(newRetirementApp(""), false, nativeServices{
		ready: func(context.Context) error { return nil }, checkApp: u.check,
		check: func(context.Context, string) (AddonReleaseInfo, error) {
			t.Fatal("bundle checker called")
			return AddonReleaseInfo{}, nil
		},
		apply: func(context.Context, string, AddonReleaseInfo) (AddonUpdateResult, error) {
			t.Fatal("bundle installer called")
			return AddonUpdateResult{}, nil
		},
		applyApp: func(ctx context.Context, r AppReleaseInfo) (AppUpdateResult, error) {
			return u.apply(ctx, r, rt, func(ctx context.Context, tx appTransaction) error {
				handoffs++
				if tx.OldVersion != "1.9.0" || tx.Version != "1.9.16" || !reflect.DeepEqual(tx.Args, rt.Args) {
					t.Fatalf("wrong transaction: %+v", tx)
				}
				assertAppBytes(t, tx.path("candidate.exe"), exe)
				return runAppTransaction(ctx, tx, appWorkerOps{waitParent: func(context.Context) error { return nil }, move: func(from, to string) error {
					moves++
					if !(from == target && to == tx.path("backup.exe") || from == tx.path("candidate.exe") && to == target) {
						t.Fatalf("non-app swap: %s -> %s", from, to)
					}
					return appMoveNew(from, to)
				}, start: func(path string, args []string, id string) (appChild, error) {
					if path != target || id != tx.ID || !reflect.DeepEqual(args, tx.Args) {
						t.Fatal("wrong launch binding")
					}
					assertAppBytes(t, path, exe)
					return &appFakeChild{}, nil
				}})
			})
		},
	})
	defer b.Close()
	for _, method := range []string{"checkAddon", "applyAddon", "afterAppUpdate", "extraList"} {
		var args []json.RawMessage
		if method == "applyAddon" {
			args = nativeArgs("1.9.16")
		}
		if _, e = b.Call(method, args); e == nil {
			t.Fatalf("retired bridge exposed %s", method)
		}
	}
	if _, e = b.Call("reportRefresh", nil); e != nil {
		t.Fatal(e)
	}
	if _, e = b.Call("appReady", nil); e != nil {
		t.Fatal(e)
	}
	offer, e := b.Call("checkAppStartup", nil)
	if e != nil {
		t.Fatal(e)
	}
	v := offer.(nativeOffer)
	if !v.Available || v.Version != "1.9.16" {
		t.Fatalf("offer %+v", v)
	}
	result, e := b.Call("applyApp", nativeArgs("1.9.16"))
	if e != nil || !result.(AppUpdateResult).RestartReady || handoffs != 1 || moves != 2 {
		t.Fatalf("apply %v %v handoffs=%d moves=%d", result, e, handoffs, moves)
	}
	assertAppBytes(t, target, exe)
	for _, p := range []string{"Interface/AddOns/RelaxRaid/Core.lua", "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", "neighbour.txt"} {
		assertAppBytes(t, filepath.Join(root, p), []byte("untouched"))
	}
	t.Logf("published 1.9.0 checked, downloaded, verified and swapped actual 1.9.16 EXE SHA256 %s; requests=%v; no bundle requested/installed", appDigest(exe), requests)
}
func TestPublished190ProducesRealisticQuarantine(t *testing.T) {
	game := os.Getenv("RC_PUBLISHED_GAME")
	if game == "" {
		t.Fatal("fixture destination required")
	}
	addonPut(t, game, "Wow.exe", "synthetic")
	for _, name := range []string{"ForeverCoach", "RelaxRaid", "RelaxQuestPlanner", "Journey"} {
		addonPut(t, game, "Interface/AddOns/"+name+"/Core.lua", name)
		addonPut(t, game, "Interface/AddOns/"+name+"/unbundled/keep.txt", "restored extra: "+name)
	}
	addonPut(t, game, "Interface/AddOns/ForeverCoach/ForeverCoach.toc", "## Title: Relax Coach\n## Version: 1.8.2\nCore.lua\n")
	addonPut(t, game, "Interface/AddOns/Journey/Journey.toc", "## Title: Relax Journey\n## Version: 4.00.04\nCore.lua\n")
	accountSave(t, game, "A#1", "Alpha")
	addonPut(t, game, "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", `RelaxRaidDB={version=1,ranks={["Alia-Stone-PvP-EU"]={result="officer",guild="Invented Guild",readAt=1800000000}}}`)
	addonPut(t, game, "WTF/Account/A#1/SavedVariables/RelaxRaidDB.lua", "stray variable-named file")
	addonPut(t, game, "Interface/AddOns/AHProfit/keep.lua", "profit")
	addonPut(t, game, "Interface/AddOns/Foreign/keep.lua", "neighbour")
	result := retireGame(context.Background(), game, func(context.Context) (bool, error) { return false, nil })
	if len(result.Moved) != 5 || len(result.Skipped) > 0 {
		t.Fatalf("published quarantine %+v", result)
	}
	if _, e := os.Stat(filepath.Join(game, "WTF/Account/A#1/SavedVariables/RelaxRaid.lua")); e != nil {
		t.Fatal(e)
	}
	t.Log(fmt.Sprintf("published retirement moved %d entries; real RelaxRaid.lua left in place", len(result.Moved)))
}
